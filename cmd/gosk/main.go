package main

import (
	"errors"
	"flag"
	"fmt"
	"image"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"windows-gosk-manager/internal/i18n"
	"windows-gosk-manager/internal/sys"
	"windows-gosk-manager/internal/ui"
)

const navOrderFreezeDuration = 3 * time.Second

type detailReq struct {
	id         ui.RowID
	pid        int32
	ppid       int32
	createTime int64
	name       string
	isGroup    bool
	count      int
}

type detailSnapshot struct {
	valid      bool
	req        detailReq
	detail     sys.ProcDetail
	renderedW  int
	lastRender string
}

func main() {
	debugFlag := flag.Bool("debug", false, "Show developer columns and diagnostics")
	langFlag := flag.String("lang", "", "UI language (e.g. ja, en; auto-detected if empty)")
	flag.Parse()
	debugMode := *debugFlag
	tr := i18n.NewI18n(*langFlag)

	// 透過背景の Windows Terminal と VSCode 統合ターミナルの両方で違和感なく表示するため
	// ベース背景は ColorDefault（透過）とし、フローティングモーダルのみ不透明ダーク背景にする。
	tview.Styles.PrimitiveBackgroundColor = tcell.ColorDefault

	app := tview.NewApplication().EnableMouse(true)
	collector := sys.NewCollector()
	defer collector.Close()

	isAdmin := sys.IsElevated()
	if isAdmin {
		sys.EnableDebugPrivilege()
	}

	vm := ui.NewViewModel(debugMode, tr)
	tableContent := ui.NewProcTableContent(vm)
	pages := tview.NewPages()

	summaryView := tview.NewTextView().SetDynamicColors(true)
	summaryView.SetBackgroundColor(tcell.ColorDefault)
	summaryView.SetBorder(true).SetTitle(" " + tr.T("app.title") + " ")

	cpuView := tview.NewTextView().SetDynamicColors(true)
	cpuView.SetBackgroundColor(tcell.ColorDefault)
	cpuView.SetBorder(true).SetTitle(" CPU Cores (--debug) ")

	sysView := tview.NewTextView().SetDynamicColors(true)
	sysView.SetBackgroundColor(tcell.ColorDefault)
	sysView.SetBorder(true).SetTitle(" RAM & GPU (--debug) ")

	debugTopBar := tview.NewFlex().
		AddItem(cpuView, 0, 3, false).
		AddItem(sysView, 0, 2, false)
	debugTopBar.SetBackgroundColor(tcell.ColorDefault)

	filterInput := tview.NewInputField().
		SetLabel(" " + tr.T("filter.label")).
		SetFieldBackgroundColor(ui.SelectedRowBg)
	filterInput.SetBackgroundColor(tcell.ColorDefault)

	table := tview.NewTable().
		SetContent(tableContent).
		SetFixed(1, 0).
		SetSelectable(true, false).
		SetSelectedStyle(tcell.StyleDefault.Foreground(tcell.ColorWhite).Background(ui.SelectedRowBg).Attributes(tcell.AttrBold))
	table.SetBackgroundColor(tcell.ColorDefault)
	if debugMode {
		table.SetBorder(true).SetTitle(" Processes [--debug] ")
	} else {
		table.SetBorder(true).SetTitle(" " + tr.T("table.title") + " ")
	}

	// プロセステーブル右端に軽量なスクロールバー（┃ / │）を描画する
	table.SetDrawFunc(func(screen tcell.Screen, x, y, width, height int) (int, int, int, int) {
		ix, iy, iw, ih := x+1, y+1, width-2, height-2
		if iw <= 0 || ih <= 0 {
			return ix, iy, iw, ih
		}
		visibleRows := ih - 1 // 1行目は固定ヘッダー
		totalRows := len(vm.Rows)
		if iw > 12 && visibleRows > 0 && totalRows > visibleRows {
			rowOff, _ := table.GetOffset()
			ui.DrawVerticalScrollbar(screen, ix+iw-1, iy+1, visibleRows, rowOff, totalRows, tcell.ColorDefault)
			return ix, iy, iw - 1, ih
		}
		return ix, iy, iw, ih
	})

	detailView := tview.NewTextView().
		SetDynamicColors(true).
		SetWrap(false)
	detailView.SetBackgroundColor(tcell.ColorDefault)
	detailView.SetBorder(true).SetTitle(" " + tr.T("detail.title") + " ")

	helpBarText := tr.T("help.bar")
	if debugMode {
		helpBarText = " [yellow]Click[white]:Sort [yellow]Shift+Click[white]:2nd [yellow]Space[white]:Select/Unselect [yellow]Esc[white]:Clear [yellow]Enter[white]:Tree [yellow]t[white]:Mode [yellow]/[white]:Filter [yellow]p[white]:Pause [yellow]x/X[white]:Kill/Tree [yellow]i[white]:Info [yellow]A[white]:Admin [yellow]?[white]:Help [yellow]q[white]:Quit"
	}
	helpView := tview.NewTextView().SetDynamicColors(true).SetWrap(false).SetText(helpBarText)
	helpView.SetBackgroundColor(tcell.ColorDefault)

	mainLayout := tview.NewFlex().SetDirection(tview.FlexRow)
	mainLayout.SetBackgroundColor(tcell.ColorDefault)
	if debugMode {
		mainLayout.AddItem(debugTopBar, 6, 0, false)
	} else {
		mainLayout.AddItem(summaryView, 3, 0, false)
	}
	detailHeight := 3
	if debugMode {
		detailHeight = 5
	}
	mainLayout.
		AddItem(filterInput, 1, 0, false).
		AddItem(table, 0, 1, true).
		AddItem(detailView, detailHeight, 0, false).
		AddItem(helpView, 1, 0, false)

	pages.AddPage("main", mainLayout, true, true)

	var (
		latest           sys.Snapshot
		paused           atomic.Bool
		filterActive     atomic.Bool
		modalOpen        atomic.Bool
		focusedID        ui.RowID
		statusMsg        string
		statusUntil      time.Time
		navFreezeUntil   time.Time
		viewportDetached bool // ホイール等でカーソルから離れてスクロール中か
		lastErrLog       string
		lastTopRows      int
		currentDetail    detailSnapshot
	)

	setStatus := func(msg string) {
		statusMsg = msg
		statusUntil = time.Now().Add(4 * time.Second)
	}

	isOrderFrozen := func() bool {
		return len(vm.Selected) > 0 || viewportDetached || time.Now().Before(navFreezeUntil)
	}

	touchNavFreeze := func() {
		navFreezeUntil = time.Now().Add(navOrderFreezeDuration)
	}

	updateTableTitle := func() {
		base := tr.T("table.title")
		if debugMode {
			base = "Processes [--debug]"
		}
		total := len(vm.Rows)
		if total == 0 {
			table.SetTitle(fmt.Sprintf(" %s (0) ", base))
			return
		}
		selRow, _ := table.GetSelection()
		cur := selRow
		if cur < 1 {
			cur = 1
		}
		if cur > total {
			cur = total
		}
		table.SetTitle(fmt.Sprintf(" %s (%d / %d) ", base, cur, total))
	}

	renderDetailView := func(width int) {
		if !currentDetail.valid {
			detailView.SetText("")
			return
		}
		if width <= 0 {
			_, _, width, _ = detailView.GetInnerRect()
		}
		if width <= 0 {
			width = 76
		}
		req := currentDetail.req
		d := currentDetail.detail
		nameEsc := tview.Escape(req.name)
		var out string
		if debugMode {
			header := fmt.Sprintf("[yellow]%s[white] (PID:%d / PPID:%d / CT:%d)", nameEsc, req.pid, req.ppid, req.createTime)
			if req.isGroup {
				header = fmt.Sprintf("[aqua]%s[white] (%d procs, rep PID:%d)", nameEsc, req.count, req.pid)
			}
			exeLine := "EXE: " + tview.Escape(ui.TruncatePlain(d.Exe, max(10, width-5)))
			cmdLine := "CMD: " + tview.Escape(ui.TruncatePlain(d.Cmd, max(10, width-5)))
			out = ui.TruncateTagged(header, width) + "\n" + exeLine + "\n" + cmdLine
		} else {
			baseExe := "-"
			if d.Exe != "" && d.Exe != "-" {
				baseExe = tview.Escape(filepath.Base(d.Exe))
			}
			var raw string
			if req.isGroup {
				raw = tr.Tf("detail.group", nameEsc, req.count, baseExe)
			} else {
				raw = tr.Tf("detail.single", nameEsc, baseExe)
			}
			out = ui.TruncateTagged(raw, width)
		}
		if currentDetail.renderedW == width && currentDetail.lastRender == out {
			return
		}
		currentDetail.renderedW = width
		currentDetail.lastRender = out
		detailView.SetText(out)
	}

	// 端末リサイズ時にも下部詳細ペインの幅合わせ省略を再計算する
	detailView.SetDrawFunc(func(screen tcell.Screen, x, y, width, height int) (int, int, int, int) {
		ix, iy, iw, ih := x+1, y+1, width-2, height-2
		if currentDetail.valid && iw > 0 && iw != currentDetail.renderedW {
			renderDetailView(iw)
		}
		return ix, iy, iw, ih
	})

	localizeKillErr := func(err error) string {
		switch {
		case errors.Is(err, sys.ErrAccessDenied):
			return tr.T("err.access_denied")
		case errors.Is(err, sys.ErrProcessRecycled):
			return tr.T("err.recycled")
		case errors.Is(err, sys.ErrCreateTimeVerify):
			return tr.T("err.verify_failed")
		default:
			return tr.T("err.unknown")
		}
	}

	// 最新1件だけ処理する詳細取得ワーカー
	detailCh := make(chan detailReq, 1)
	go func() {
		for req := range detailCh {
			d := collector.GetDetail(req.pid, req.createTime)
			app.QueueUpdateDraw(func() {
				if focusedID != req.id {
					return
				}
				currentDetail = detailSnapshot{
					valid:  true,
					req:    req,
					detail: d,
				}
				renderDetailView(0)
			})
		}
	}()

	requestDetailForRow := func(rowIdx int) {
		if rowIdx < 0 || rowIdx >= len(vm.Rows) {
			currentDetail = detailSnapshot{}
			detailView.SetText("")
			return
		}
		r := vm.Rows[rowIdx]
		focusedID = r.ID
		req := detailReq{
			id:         r.ID,
			pid:        r.PID,
			ppid:       r.PPID,
			createTime: r.CreateTime,
			name:       r.Name,
			isGroup:    r.IsGroup,
			count:      r.ChildCount,
		}
		select {
		case <-detailCh:
		default:
		}
		select {
		case detailCh <- req:
		default:
		}
	}

	renderHeaderAndBars := func() {
		if statusMsg != "" && time.Now().After(statusUntil) {
			statusMsg = ""
		}

		ramPct := 0.0
		if latest.RAMTotal > 0 {
			ramPct = float64(latest.RAMUsed) / float64(latest.RAMTotal) * 100
		}

		if !debugMode {
			gpuPart := ""
			if latest.GPU.Available {
				engNote := ""
				if latest.GPU.TopEngine != "" && latest.GPU.TopEngine != "3D" && latest.GPU.UtilPercent >= 1.0 {
					engNote = " " + latest.GPU.TopEngine
				}
				gpuPart = fmt.Sprintf("  %s %s %4.1f%%%s (%.1fG)",
					tr.T("bar.gpu"), makeBar(latest.GPU.UtilPercent, 6), latest.GPU.UtilPercent, engNote, toGB(latest.GPU.DedicatedByte))
			}
			adminPart := "[yellow]" + tr.T("mode.user") + "[white]"
			if isAdmin {
				adminPart = "[green]" + tr.T("mode.admin") + "[white]"
			}
			statePart := ""
			if paused.Load() || filterActive.Load() {
				statePart = "  [red]" + tr.T("state.paused") + "[white]"
			} else if isOrderFrozen() {
				statePart = "  [gray]" + tr.T("state.order_locked") + "[white]"
			}
			selPart := ""
			if len(vm.Selected) > 0 {
				selPart = "  [#5eead4::b]" + tr.Tf("state.selected", len(vm.Selected)) + "[-:-:-]"
			}
			msgPart := ""
			if statusMsg != "" {
				msgPart = "  " + statusMsg
			}
			summaryView.SetText(fmt.Sprintf(
				" %s %s %4.1f%%  %s %s %.1f/%.1fG%s  %s%s%s%s",
				tr.T("bar.cpu"), makeBar(latest.TotalCPUPercent, 8), latest.TotalCPUPercent,
				tr.T("bar.mem"), makeBar(ramPct, 8), toGB(latest.RAMUsed), toGB(latest.RAMTotal),
				gpuPart, adminPart, statePart, selPart, msgPart,
			))
			return
		}

		// --debug モード: コア別表示＋アダプタ別GPU表示
		colsPerRow := 4
		if len(latest.CorePercents) <= 12 {
			colsPerRow = 3
		}
		var cb strings.Builder
		for i, pct := range latest.CorePercents {
			fmt.Fprintf(&cb, "C%02d %s %5.1f%%  ", i, makeBar(pct, 6), pct)
			if (i+1)%colsPerRow == 0 {
				cb.WriteByte('\n')
			}
		}
		cpuView.SetText(cb.String())

		var gpuLines []string
		if !latest.GPU.Available {
			gpuLines = append(gpuLines, "GPU: N/A")
		} else if len(latest.GPU.Adapters) <= 1 {
			eng := latest.GPU.TopEngine
			if eng != "" {
				eng = " [" + eng + "]"
			}
			sharedWarn := ""
			if latest.GPU.SharedByte > 256*1024*1024 {
				sharedWarn = fmt.Sprintf(" [yellow]+%.1fG Sh[white]", toGB(latest.GPU.SharedByte))
			}
			gpuLines = append(gpuLines, fmt.Sprintf("GPU %s %4.1f%%%s  VRAM %.1fG%s",
				makeBar(latest.GPU.UtilPercent, 8), latest.GPU.UtilPercent, eng, toGB(latest.GPU.DedicatedByte), sharedWarn))
		} else {
			for i, a := range latest.GPU.Adapters {
				eng := a.TopEngine
				if eng != "" {
					eng = " [" + eng + "]"
				}
				gpuLines = append(gpuLines, fmt.Sprintf("GPU%d %s %4.1f%%%s  %.1fG",
					i, makeBar(a.UtilPercent, 6), a.UtilPercent, eng, toGB(a.DedicatedByte)))
			}
		}

		cpuRows := (len(latest.CorePercents)+colsPerRow-1)/colsPerRow + 2
		sysRows := 4 + len(gpuLines) + 1
		neededRows := max(6, max(cpuRows, sysRows))
		if neededRows > 11 {
			neededRows = 11
		}
		if neededRows != lastTopRows {
			lastTopRows = neededRows
			mainLayout.ResizeItem(debugTopBar, neededRows, 0)
		}

		adminBadge := "[yellow][USER (A:Admin)][white]"
		if isAdmin {
			adminBadge = "[green][ADMIN][white]"
		}
		stateBadge := "[green]LIVE[white]"
		if paused.Load() || filterActive.Load() {
			stateBadge = "[red]PAUSED[white]"
		} else if isOrderFrozen() {
			stateBadge = "[gray]LOCKED[white]"
		}
		selBadge := ""
		if len(vm.Selected) > 0 {
			selBadge = fmt.Sprintf("  [#5eead4::b]Selected:%d (Esc:Clear)[-:-:-]", len(vm.Selected))
		}
		msgLine := ""
		if statusMsg != "" {
			msgLine = "  " + statusMsg
		}

		sysView.SetText(fmt.Sprintf(
			"RAM %s %.1f/%.1fG\n  [gray]Priv %.1fG | OS/Shared %.1fG[white]\n%s\n%s %s%s%s",
			makeBar(ramPct, 8), toGB(latest.RAMUsed), toGB(latest.RAMTotal),
			toGB(latest.RAMProcSum), toGB(latest.RAMOSShared),
			strings.Join(gpuLines, "\n"), adminBadge, stateBadge, selBadge, msgLine,
		))
	}

	// refreshTableKeepingCursor は一覧を再構築する。
	// tview.Table.Select() は内部で clampToSelection を立ててスクロール位置をカーソル行へ強制引き戻しするため、
	// 定期更新やホイールスクロール中（viewportDetached）は不要な Select() を呼ばずビューポートを維持する。
	refreshTableKeepingCursor := func(allowSort bool) {
		selRow, _ := table.GetSelection()
		if focusedID == "" && selRow > 0 && selRow-1 < len(vm.Rows) {
			focusedID = vm.Rows[selRow-1].ID
		}
		if allowSort {
			vm.FreezeOrder = false
		} else {
			vm.FreezeOrder = isOrderFrozen()
		}
		vm.Rebuild()
		renderHeaderAndBars()

		if len(vm.Rows) == 0 {
			tableContent.SetCursorRow(0)
			currentDetail = detailSnapshot{}
			detailView.SetText("")
			updateTableTitle()
			return
		}

		if !allowSort && viewportDetached && selRow >= 1 && selRow <= len(vm.Rows) {
			tableContent.SetCursorRow(selRow)
			focusedID = vm.Rows[selRow-1].ID
			updateTableTitle()
			return
		}

		targetIdx := vm.FindRowByID(focusedID)
		var nextRow int
		if targetIdx >= 0 {
			nextRow = targetIdx + 1
		} else if selRow > 0 && selRow <= len(vm.Rows) {
			nextRow = selRow
			focusedID = vm.Rows[selRow-1].ID
		} else {
			nextRow = 1
			focusedID = vm.Rows[0].ID
		}

		tableContent.SetCursorRow(nextRow)
		if allowSort || nextRow != selRow {
			table.Select(nextRow, 0)
		}
		updateTableTitle()
	}

	closeModal := func() {
		pages.RemovePage("modal")
		modalOpen.Store(false)
		app.SetFocus(table)
	}

	modalBg := tcell.NewRGBColor(28, 34, 46)
	modalBtnBg := tcell.NewRGBColor(55, 65, 81)

	showConfirmModal := func(title, text, confirmLabel string, onConfirm func()) {
		modalOpen.Store(true)
		modal := tview.NewModal().
			SetText(title + "\n\n" + text).
			SetBackgroundColor(modalBg).
			SetTextColor(tcell.ColorWhite).
			SetButtonBackgroundColor(modalBtnBg).
			SetButtonTextColor(tcell.ColorWhite).
			AddButtons([]string{confirmLabel, tr.T("modal.btn.cancel")}).
			SetDoneFunc(func(buttonIndex int, _ string) {
				closeModal()
				if buttonIndex == 0 && onConfirm != nil {
					onConfirm()
				}
			})
		modal.SetBorderColor(tcell.ColorYellow)
		pages.AddPage("modal", modal, true, true)
		app.SetFocus(modal)
	}

	showInfoModal := func(title, text string, iconImg image.Image) {
		modalOpen.Store(true)

		tv := tview.NewTextView().
			SetDynamicColors(true).
			SetWrap(true).
			SetWordWrap(true).
			SetScrollable(true).
			SetTextColor(tcell.ColorWhite).
			SetText(text)
		tv.SetBackgroundColor(modalBg)

		tv.SetInputCapture(func(ev *tcell.EventKey) *tcell.EventKey {
			switch ev.Key() {
			case tcell.KeyEscape, tcell.KeyEnter:
				closeModal()
				return nil
			}
			if ev.Rune() == 'q' || ev.Rune() == ' ' {
				closeModal()
				return nil
			}
			return ev
		})

		footerLeft := tview.NewTextView().
			SetDynamicColors(true).
			SetWrap(false).
			SetText(tr.T("modal.footer.close"))
		footerLeft.SetBackgroundColor(modalBg)

		footerRight := tview.NewTextView().
			SetDynamicColors(true).
			SetWrap(false).
			SetTextAlign(tview.AlignRight)
		footerRight.SetBackgroundColor(modalBg)

		footerBar := tview.NewFlex().
			AddItem(footerLeft, 0, 1, false).
			AddItem(footerRight, 16, 0, false)
		footerBar.Box = tview.NewBox().SetBackgroundColor(modalBg)

		divider := tview.NewBox().SetBackgroundColor(modalBg)
		divider.SetDrawFunc(func(screen tcell.Screen, x, y, width, height int) (int, int, int, int) {
			lineStyle := tcell.StyleDefault.Foreground(tcell.ColorDarkGray).Background(modalBg)
			for i := 0; i < width; i++ {
				screen.SetContent(x+i, y, '─', nil, lineStyle)
			}
			return x, y, width, height
		})

		var body tview.Primitive
		if iconImg != nil {
			imgView := tview.NewImage().
				SetImage(iconImg).
				SetColors(tview.TrueColor).
				SetDithering(tview.DitheringFloydSteinberg).
				SetSize(8, 16)
			imgView.SetBackgroundColor(modalBg)

			spacerBottom := tview.NewBox().SetBackgroundColor(modalBg)
			leftCol := tview.NewFlex().SetDirection(tview.FlexRow).
				AddItem(imgView, 8, 0, false).
				AddItem(spacerBottom, 0, 1, false)
			leftCol.Box = tview.NewBox().SetBackgroundColor(modalBg)

			spacerMid := tview.NewBox().SetBackgroundColor(modalBg)
			bodyFlex := tview.NewFlex().
				AddItem(leftCol, 18, 0, false).
				AddItem(spacerMid, 2, 0, false).
				AddItem(tv, 0, 1, true)
			bodyFlex.Box = tview.NewBox().SetBackgroundColor(modalBg)
			body = bodyFlex
		} else {
			body = tv
		}

		modalRoot := tview.NewFlex().SetDirection(tview.FlexRow).
			AddItem(body, 0, 1, true).
			AddItem(divider, 1, 0, false).
			AddItem(footerBar, 1, 0, false)
		modalRoot.Box = tview.NewBox().
			SetBackgroundColor(modalBg).
			SetBorder(true).
			SetBorderColor(tcell.ColorLightCyan).
			SetTitle(" " + title + " ").
			SetTitleColor(tcell.ColorYellow).
			SetBorderPadding(1, 0, 2, 2)

		var (
			cachedWrapW  int
			cachedLines  int
			lastPosLabel string
		)
		tv.SetDrawFunc(func(screen tcell.Screen, x, y, width, height int) (int, int, int, int) {
			if width <= 4 || height <= 0 {
				return x, y, width, height
			}
			textW := width - 2
			if textW != cachedWrapW {
				cachedWrapW = textW
				cachedLines = len(tview.WordWrap(text, textW))
			}
			rowOff, _ := tv.GetScrollOffset()
			if cachedLines > height {
				ui.DrawVerticalScrollbar(screen, x+width-1, y, height, rowOff, cachedLines, modalBg)
				endLine := min(cachedLines, rowOff+height)
				startLine := min(cachedLines, rowOff+1)
				posLabel := fmt.Sprintf("[gray]%d-%d / %d[white]", startLine, endLine, cachedLines)
				if posLabel != lastPosLabel {
					lastPosLabel = posLabel
					footerRight.SetText(posLabel)
				}
				return x, y, width - 2, height
			}
			if lastPosLabel != "" {
				lastPosLabel = ""
				footerRight.SetText("")
			}
			return x, y, width, height
		})

		overlay := ui.NewFloatingOverlay(modalRoot, 90, 22)
		pages.AddPage("modal", overlay, true, true)
		app.SetFocus(tv)
	}

	triggerKill := func(treeKill bool) {
		selRow, _ := table.GetSelection()
		res := vm.ResolveKillTargets(selRow-1, treeKill)
		if len(res.Targets) == 0 {
			if len(res.SkippedProtected) > 0 {
				setStatus("[yellow]" + tr.Tf("kill.protected.only", strings.Join(res.SkippedProtected, ", ")) + "[white]")
				renderHeaderAndBars()
			}
			return
		}

		modeName := tr.T("kill.title.single")
		if treeKill {
			modeName = tr.T("kill.title.tree")
		} else if res.IsGroupAction || len(res.Targets) > 1 {
			modeName = tr.Tf("kill.title.group", len(res.Targets))
		}

		preview := strings.Join(res.Labels[:min(6, len(res.Labels))], "\n")
		if len(res.Labels) > 6 {
			preview += "\n" + tr.Tf("kill.more", len(res.Labels)-6)
		}
		if len(res.SkippedProtected) > 0 {
			preview += "\n" + tr.Tf("kill.protected.skipped", len(res.SkippedProtected))
		}

		showConfirmModal(modeName, tr.Tf("kill.confirm.body", len(res.Targets), preview), tr.T("modal.btn.confirm"), func() {
			var failed int
			var firstErr error
			for _, t := range res.Targets {
				if err := sys.TerminatePID(t.PID, t.CreateTime); err != nil {
					failed++
					if firstErr == nil {
						firstErr = err
					}
				}
			}
			vm.ClearSelection()
			viewportDetached = false
			navFreezeUntil = time.Time{}
			if failed > 0 {
				if firstErr != nil {
					lastErrLog = firstErr.Error()
				}
				if debugMode {
					setStatus(fmt.Sprintf("[red]%d failed: %s[white]", failed, tview.Escape(lastErrLog)))
				} else {
					setStatus("[red]" + tr.Tf("kill.fail", failed, localizeKillErr(firstErr)) + "[white]")
				}
			} else {
				setStatus("[green]" + tr.Tf("kill.ok", len(res.Targets)) + "[white]")
			}
			renderHeaderAndBars()
		})
	}

	filterInput.SetChangedFunc(func(text string) {
		vm.Filter = text
		viewportDetached = false
		refreshTableKeepingCursor(true)
	})
	filterInput.SetDoneFunc(func(key tcell.Key) {
		if key == tcell.KeyEscape {
			filterInput.SetText("")
			vm.Filter = ""
		}
		filterActive.Store(false)
		viewportDetached = false
		app.SetFocus(table)
		refreshTableKeepingCursor(true)
	})

	table.SetMouseCapture(func(action tview.MouseAction, event *tcell.EventMouse) (tview.MouseAction, *tcell.EventMouse) {
		x, y := event.Position()
		_, ty, _, _ := table.GetInnerRect()

		if action == tview.MouseScrollUp || action == tview.MouseScrollDown {
			viewportDetached = true
			touchNavFreeze()
			renderHeaderAndBars()
			return action, event
		}

		if action == tview.MouseLeftClick && y == ty {
			_, col := table.CellAt(x, y)
			cols := vm.ActiveCols()
			if col >= 0 && col < len(cols) {
				vm.ToggleSort(cols[col], event.Modifiers()&tcell.ModShift != 0)
				viewportDetached = false
				navFreezeUntil = time.Time{}
				refreshTableKeepingCursor(true)
				return action, nil
			}
		}

		if y > ty {
			row, _ := table.CellAt(x, y)
			idx := row - 1
			if idx >= 0 && idx < len(vm.Rows) {
				switch action {
				case tview.MouseLeftDoubleClick:
					viewportDetached = false
					touchNavFreeze()
					if vm.ToggleExpand(idx) {
						refreshTableKeepingCursor(false)
						return action, nil
					}
				case tview.MouseLeftClick:
					viewportDetached = false
					touchNavFreeze()
					mods := event.Modifiers()
					if mods&tcell.ModCtrl != 0 {
						vm.ToggleSelect(idx)
						tableContent.SetCursorRow(row)
						table.Select(row, 0)
						renderHeaderAndBars()
						return action, nil
					}
					if mods&tcell.ModShift != 0 {
						vm.SelectRange(idx)
						tableContent.SetCursorRow(row)
						table.Select(row, 0)
						renderHeaderAndBars()
						return action, nil
					}
					vm.AnchorRow = idx
					renderHeaderAndBars()
				}
			}
		}
		return action, event
	})

	table.SetSelectionChangedFunc(func(row, _ int) {
		tableContent.SetCursorRow(row)
		updateTableTitle()
		if row > 0 {
			requestDetailForRow(row - 1)
		}
	})

	app.SetInputCapture(func(ev *tcell.EventKey) *tcell.EventKey {
		if modalOpen.Load() || app.GetFocus() == filterInput {
			return ev
		}

		switch ev.Key() {
		case tcell.KeyUp, tcell.KeyDown, tcell.KeyPgUp, tcell.KeyPgDn, tcell.KeyHome, tcell.KeyEnd:
			viewportDetached = false
			touchNavFreeze()
			renderHeaderAndBars()
		}

		if ev.Modifiers()&tcell.ModShift != 0 {
			selRow, _ := table.GetSelection()
			idx := selRow - 1
			if ev.Key() == tcell.KeyDown && idx+1 < len(vm.Rows) {
				if vm.AnchorRow < 0 {
					vm.AnchorRow = max(0, idx)
				}
				vm.SelectRange(idx + 1)
				tableContent.SetCursorRow(selRow + 1)
				table.Select(selRow+1, 0)
				renderHeaderAndBars()
				return nil
			}
			if ev.Key() == tcell.KeyUp && idx-1 >= 0 {
				if vm.AnchorRow < 0 {
					vm.AnchorRow = idx
				}
				vm.SelectRange(idx - 1)
				tableContent.SetCursorRow(selRow - 1)
				table.Select(selRow-1, 0)
				renderHeaderAndBars()
				return nil
			}
		}

		switch ev.Key() {
		case tcell.KeyEnter:
			viewportDetached = false
			touchNavFreeze()
			selRow, _ := table.GetSelection()
			if vm.ToggleExpand(selRow - 1) {
				refreshTableKeepingCursor(false)
			}
			return nil
		case tcell.KeyEscape:
			if len(vm.Selected) > 0 {
				vm.ClearSelection()
				viewportDetached = false
				navFreezeUntil = time.Time{}
				refreshTableKeepingCursor(true)
				return nil
			}
			if vm.Filter != "" {
				filterInput.SetText("")
				vm.Filter = ""
				viewportDetached = false
				navFreezeUntil = time.Time{}
				refreshTableKeepingCursor(true)
				return nil
			}
			if viewportDetached {
				viewportDetached = false
				renderHeaderAndBars()
			}
			return nil
		}

		switch ev.Rune() {
		case 'q':
			app.Stop()
			return nil
		case 'p':
			paused.Store(!paused.Load())
			renderHeaderAndBars()
			return nil
		case 't':
			vm.TreeMode = !vm.TreeMode
			viewportDetached = false
			navFreezeUntil = time.Time{}
			refreshTableKeepingCursor(true)
			return nil
		case '/':
			filterActive.Store(true)
			app.SetFocus(filterInput)
			renderHeaderAndBars()
			return nil
		case ' ':
			touchNavFreeze()
			selRow, _ := table.GetSelection()
			vm.ToggleSelect(selRow - 1)
			renderHeaderAndBars()
			return nil
		case 'x':
			triggerKill(false)
			return nil
		case 'X':
			triggerKill(true)
			return nil
		case 'i':
			selRow, _ := table.GetSelection()
			idx := selRow - 1
			if idx >= 0 && idx < len(vm.Rows) {
				r := vm.Rows[idx]
				d := collector.GetDetail(r.PID, r.CreateTime)
				iconImg, iconSrc, iconErr := sys.ExtractExeIconDetailed(d.Exe)
				nameEsc := tview.Escape(r.Name)
				exeEsc := tview.Escape(d.Exe)
				optsFormatted := ui.FormatLaunchOptions(d.Exe, d.Cmd, tr.T("info.cmd.none"))
				info := fmt.Sprintf("[yellow]%s[white]\n%s\n\n[yellow]%s[white]\n%s\n\n[yellow]%s[white]\n%s",
					tr.T("info.app"), nameEsc,
					tr.T("info.exe"), exeEsc,
					tr.T("info.cmd"), optsFormatted)
				if debugMode {
					iconDiag := "N/A"
					if iconImg != nil {
						b := iconImg.Bounds()
						iconDiag = fmt.Sprintf("[green]OK[white] (%dx%d via %s)", b.Dx(), b.Dy(), iconSrc)
					} else if iconErr != nil {
						iconDiag = fmt.Sprintf("[red]FAILED[white] (%s)", tview.Escape(iconErr.Error()))
					}
					info = fmt.Sprintf("[yellow]Name[white]  %s\n[yellow]IDs[white]   PID=%d  PPID=%d  CreateTime=%d\n[yellow]Icon[white]  %s\n\n[yellow]EXE[white]\n%s\n\n[yellow]CMD[white]\n%s",
						nameEsc, r.PID, r.PPID, r.CreateTime, iconDiag, exeEsc, optsFormatted)
				}
				showInfoModal(tr.T("info.title"), info, iconImg)
			}
			return nil
		case '?':
			helpBody := tr.T("help.body")
			if debugMode && lastErrLog != "" {
				helpBody += "\n\n[red]Last OS Error[white]\n" + tview.Escape(lastErrLog)
			}
			showInfoModal(tr.T("help.title"), helpBody, nil)
			return nil
		case 'A':
			if isAdmin {
				setStatus("[green]" + tr.T("admin.already") + "[white]")
				renderHeaderAndBars()
				return nil
			}
			showConfirmModal(
				tr.T("admin.confirm.title"),
				tr.T("admin.confirm.body"),
				tr.T("modal.btn.relaunch"),
				func() {
					if err := sys.RelaunchAsAdmin(); err != nil {
						setStatus("[red]" + tr.T("admin.canceled") + "[white]")
						renderHeaderAndBars()
						return
					}
					app.Stop()
				},
			)
			return nil
		case '1', '2', '3', '4', '5', '6':
			cols := vm.ActiveCols()
			idx := int(ev.Rune() - '1')
			if idx >= 0 && idx < len(cols) {
				vm.ToggleSort(cols[idx], false)
				viewportDetached = false
				navFreezeUntil = time.Time{}
				refreshTableKeepingCursor(true)
				return nil
			}
		case '!', '"', '#', '$', '%', '@', '^', '&':
			// US配列(Shift+1..6: !@#$%^) と JIS配列(Shift+1..6: !"#$%&) の両方に対応
			shiftIdx := map[rune]int{'!': 0, '@': 1, '"': 1, '#': 2, '$': 3, '%': 4, '^': 5, '&': 5}
			cols := vm.ActiveCols()
			if idx, ok := shiftIdx[ev.Rune()]; ok && idx < len(cols) {
				vm.ToggleSort(cols[idx], true)
				viewportDetached = false
				navFreezeUntil = time.Time{}
				refreshTableKeepingCursor(true)
				return nil
			}
		}
		return ev
	})

	// 1.5秒ごとのバックグラウンド収集
	go func() {
		ticker := time.NewTicker(1500 * time.Millisecond)
		defer ticker.Stop()
		for {
			if !paused.Load() && !filterActive.Load() && !modalOpen.Load() {
				snap := collector.Collect()
				app.QueueUpdateDraw(func() {
					if snap.ProcErr {
						setStatus("[yellow]" + tr.T("err.collect_failed") + "[white]")
						renderHeaderAndBars()
						return
					}
					latest = snap
					vm.SetRaw(snap.Procs)
					refreshTableKeepingCursor(false)
				})
			}
			<-ticker.C
		}
	}()

	if err := app.SetRoot(pages, true).Run(); err != nil {
		panic(err)
	}
}

func makeBar(pct float64, width int) string {
	if pct < 0 {
		pct = 0
	} else if pct > 100 {
		pct = 100
	}
	filled := int(pct / 100 * float64(width))
	color := "green"
	if pct >= 85 {
		color = "red"
	} else if pct >= 60 {
		color = "yellow"
	}
	return fmt.Sprintf("[%s]%s[gray]%s[white]", color, strings.Repeat("█", filled), strings.Repeat("░", width-filled))
}

func toGB(b uint64) float64 { return float64(b) / (1024 * 1024 * 1024) }
