package ui

import (
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

const maxTableCols = 6

var (
	SelectedRowBg       = tcell.NewRGBColor(36, 48, 68)  // #243044 カーソル行の暗紺帯
	MultiSelectBg       = tcell.NewRGBColor(19, 78, 74)  // #134e4a 複数選択済みの濃ティール帯
	MultiSelectCursorBg = tcell.NewRGBColor(29, 99, 96)  // #1d6360 複数選択済み＋カーソル行
	HighCPURed          = tcell.NewRGBColor(255, 107, 107)
)

// ProcTableContent は tview.TableContent の省メモリ実装。
// tview.Table.Draw() の3パス描画でのポインタ競合と毎フレームの確保を両方防ぐ。
type ProcTableContent struct {
	tview.TableContentReadOnly
	vm        *ViewModel
	cursorRow int
	headers   [maxTableCols]*tview.TableCell
	pool      [][maxTableCols]*tview.TableCell
	empty     *tview.TableCell
}

func NewProcTableContent(vm *ViewModel) *ProcTableContent {
	c := &ProcTableContent{
		vm:        vm,
		cursorRow: 1,
		empty:     tview.NewTableCell("").SetBackgroundColor(tcell.ColorDefault),
	}
	for i := 0; i < maxTableCols; i++ {
		cell := tview.NewTableCell("").
			SetTextColor(tcell.ColorYellow).
			SetBackgroundColor(tcell.ColorDefault).
			SetAttributes(tcell.AttrBold).
			SetSelectable(false)
		if i == 0 {
			cell.SetExpansion(3)
		} else {
			cell.SetAlign(tview.AlignRight).SetExpansion(1)
		}
		c.headers[i] = cell
	}
	return c
}

// SetCursorRow は現在カーソルが合っている1始まり行番号を保持する（行頭 ▶ 表示用）。
func (c *ProcTableContent) SetCursorRow(row int) {
	c.cursorRow = row
}

func (c *ProcTableContent) GetRowCount() int {
	return 1 + len(c.vm.Rows)
}

func (c *ProcTableContent) GetColumnCount() int {
	return len(c.vm.ActiveCols())
}

func (c *ProcTableContent) ensurePoolRow(idx int) {
	if idx < len(c.pool) {
		return
	}
	newLen := max(idx+1, len(c.pool)*2)
	if newLen < 64 {
		newLen = 64
	}
	for len(c.pool) < newLen {
		var rowCells [maxTableCols]*tview.TableCell
		for col := 0; col < maxTableCols; col++ {
			cell := tview.NewTableCell("").SetBackgroundColor(tcell.ColorDefault)
			if col == 0 {
				cell.SetExpansion(3)
			} else {
				cell.SetAlign(tview.AlignRight).SetExpansion(1)
			}
			rowCells[col] = cell
		}
		c.pool = append(c.pool, rowCells)
	}
}

func (c *ProcTableContent) headerLabel(col SortCol) string {
	if c.vm.DebugMode {
		switch col {
		case ColName:
			if c.vm.TreeMode {
				return "NAME [TREE]"
			}
			return "NAME [FLAT]"
		case ColPID:
			return "PID"
		case ColPPID:
			return "PPID"
		case ColCPU:
			return "CPU%"
		case ColMem:
			return "PRIV MB"
		case ColThreads:
			return "THR"
		}
	}
	switch col {
	case ColName:
		if c.vm.TreeMode {
			return c.vm.Tr.T("col.app")
		}
		return c.vm.Tr.T("col.app_flat")
	case ColCPU:
		return c.vm.Tr.T("col.cpu")
	case ColMem:
		return c.vm.Tr.T("col.mem")
	}
	return ""
}

func (c *ProcTableContent) GetCell(row, col int) *tview.TableCell {
	cols := c.vm.ActiveCols()
	if col < 0 || col >= len(cols) {
		return c.empty
	}
	sortCol := cols[col]

	if row == 0 {
		cell := c.headers[col]
		cell.SetText(c.headerLabel(sortCol) + c.vm.SortBadge(sortCol))
		return cell
	}

	idx := row - 1
	if idx < 0 || idx >= len(c.vm.Rows) {
		return c.empty
	}
	c.ensurePoolRow(idx)
	cell := c.pool[idx][col]
	r := &c.vm.Rows[idx]
	selected := c.vm.Selected[r.ID]
	isCursor := row == c.cursorRow

	switch sortCol {
	case ColName:
		// フォーカス（▶）と選択状態（[ ] / [✓]）を独立して明示する
		cursorGlyph := "  "
		if isCursor {
			cursorGlyph = "[yellow]▶[-] "
		}
		checkGlyph := "[gray][ ][-] "
		if selected {
			checkGlyph = "[#5eead4::b][✓][-:-:-] "
		}
		cell.SetText(cursorGlyph + checkGlyph + r.NameEscaped)
	case ColPID:
		cell.SetText(r.PIDText)
	case ColPPID:
		cell.SetText(r.PPIDText)
	case ColCPU:
		cell.SetText(r.CPUText)
	case ColMem:
		cell.SetText(r.MemText)
	case ColThreads:
		cell.SetText(r.ThreadsText)
	}

	var fg tcell.Color
	switch {
	case r.IsGroup:
		fg = tcell.ColorLightCyan
	case r.CPU >= 50:
		fg = HighCPURed
	case r.CPU >= 20:
		fg = tcell.ColorYellow
	default:
		fg = tcell.ColorWhite
	}

	if selected {
		cell.SetTextColor(fg).
			SetBackgroundColor(MultiSelectBg).
			SetAttributes(tcell.AttrBold)
	} else {
		cell.SetTextColor(fg).
			SetBackgroundColor(tcell.ColorDefault).
			SetAttributes(tcell.AttrNone)
	}

	// カーソル行も元の文字色（水色・白・黄・赤）を活かしつつ暗帯＋太字（アプリ名は下線付き）で白飛びを防ぐ
	selBg := SelectedRowBg
	if selected {
		selBg = MultiSelectCursorBg
	}
	selAttr := tcell.AttrBold
	if sortCol == ColName {
		selAttr |= tcell.AttrUnderline
	}
	cell.SetSelectedStyle(tcell.StyleDefault.Foreground(fg).Background(selBg).Attributes(selAttr))
	return cell
}
