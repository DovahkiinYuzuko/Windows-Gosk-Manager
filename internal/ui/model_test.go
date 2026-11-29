package ui

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"windows-gosk-manager/internal/i18n"
	"windows-gosk-manager/internal/sys"
)

func TestViewModelTreeAndMultiSort(t *testing.T) {
	vm := NewViewModel(false, i18n.NewI18n("ja"))
	vm.Update([]sys.RawProc{
		{Name: "chrome.exe", LowerName: "chrome.exe", PID: 100, PPID: 1, CreateTime: 10, CPU: 5.0, MemByte: 300 << 20, Threads: 20},
		{Name: "chrome.exe", LowerName: "chrome.exe", PID: 101, PPID: 100, CreateTime: 11, CPU: 10.0, MemByte: 500 << 20, Threads: 30},
		{Name: "notepad.exe", LowerName: "notepad.exe", PID: 200, PPID: 1, CreateTime: 20, CPU: 0.5, MemByte: 20 << 20, Threads: 2},
	})

	if len(vm.Rows) != 2 {
		t.Fatalf("expected 2 grouped rows, got %d", len(vm.Rows))
	}
	if !vm.Rows[0].IsGroup || vm.Rows[0].ChildCount != 2 {
		t.Fatalf("expected chrome group first by mem desc, got %+v", vm.Rows[0])
	}
	if vm.Rows[0].MemByte != 800<<20 {
		t.Fatalf("expected summed mem 800MiB, got %d", vm.Rows[0].MemByte)
	}

	res := vm.ResolveKillTargets(0, false)
	if !res.IsGroupAction || len(res.Targets) != 2 {
		t.Fatalf("expected group kill with 2 targets, got isGroup=%v len=%d", res.IsGroupAction, len(res.Targets))
	}
	if res.Targets[0].CreateTime == 0 || res.Targets[1].CreateTime == 0 {
		t.Fatalf("expected CreateTime preserved for PID-reuse safety, got %+v", res.Targets)
	}
}

func TestProtectedProcessesBlocked(t *testing.T) {
	vm := NewViewModel(false, i18n.NewI18n("ja"))
	vm.Update([]sys.RawProc{
		{Name: "svchost.exe", LowerName: "svchost.exe", PID: 500, PPID: 4, CreateTime: 100, MemByte: 100 << 20},
		{Name: "svchost.exe", LowerName: "svchost.exe", PID: 501, PPID: 4, CreateTime: 101, MemByte: 100 << 20},
	})

	res := vm.ResolveKillTargets(0, true)
	if len(res.Targets) != 0 {
		t.Fatalf("protected process svchost.exe must not be targeted, got %+v", res.Targets)
	}
	if len(res.SkippedProtected) == 0 {
		t.Fatalf("expected skipped protected list to record svchost.exe")
	}
}

func TestPIDReuseSelectionNotInheritedAndParentTimeCheck(t *testing.T) {
	vm := NewViewModel(false, i18n.NewI18n("en"))
	vm.TreeMode = false
	vm.Update([]sys.RawProc{
		{Name: "old.exe", LowerName: "old.exe", PID: 42, PPID: 1, CreateTime: 100, MemByte: 50 << 20},
	})
	vm.ToggleSelect(0)
	if len(vm.Selected) != 1 {
		t.Fatalf("expected 1 selected row")
	}

	vm.Update([]sys.RawProc{
		{Name: "new.exe", LowerName: "new.exe", PID: 42, PPID: 1, CreateTime: 200, MemByte: 50 << 20},
		{Name: "orphan.exe", LowerName: "orphan.exe", PID: 99, PPID: 42, CreateTime: 150, MemByte: 10 << 20},
	})
	if len(vm.Selected) != 0 {
		t.Fatalf("selection must not carry over across PID reuse, got %+v", vm.Selected)
	}
	res := vm.ResolveKillTargets(0, true)
	if len(res.Targets) != 1 || res.Targets[0].PID != 42 {
		t.Fatalf("tree kill must not include process born before recycled parent, got %+v", res.Targets)
	}
}

func TestTableContentDistinctCellPointers(t *testing.T) {
	vm := NewViewModel(true, i18n.NewI18n("en"))
	vm.Update([]sys.RawProc{
		{Name: "app[1].exe", LowerName: "app[1].exe", PID: 10, PPID: 1, CreateTime: 1, CPU: 12.3, MemByte: 100 << 20, Threads: 4},
		{Name: "app2.exe", LowerName: "app2.exe", PID: 20, PPID: 1, CreateTime: 2, CPU: 1.0, MemByte: 50 << 20, Threads: 2},
	})

	tc := NewProcTableContent(vm)
	c1 := tc.GetCell(1, 0)
	c2 := tc.GetCell(2, 0)
	if c1 == c2 {
		t.Fatalf("distinct rows must return distinct *tview.TableCell pointers for 3-pass Draw safety")
	}
	if strings.Contains(c1.Text, "app[1].exe") {
		t.Fatalf("expected tview.Escape to escape brackets in process name, got %q", c1.Text)
	}
}

func TestTableContentSelectedStylePreservesForegroundColors(t *testing.T) {
	vm := NewViewModel(false, i18n.NewI18n("ja"))
	vm.Update([]sys.RawProc{
		{Name: "chrome.exe", LowerName: "chrome.exe", PID: 10, PPID: 1, CreateTime: 1, CPU: 5.0, MemByte: 500 << 20},
		{Name: "chrome.exe", LowerName: "chrome.exe", PID: 11, PPID: 10, CreateTime: 2, CPU: 5.0, MemByte: 400 << 20},
		{Name: "hot.exe", LowerName: "hot.exe", PID: 20, PPID: 1, CreateTime: 3, CPU: 65.0, MemByte: 300 << 20},
		{Name: "warm.exe", LowerName: "warm.exe", PID: 30, PPID: 1, CreateTime: 4, CPU: 25.0, MemByte: 200 << 20},
		{Name: "idle.exe", LowerName: "idle.exe", PID: 40, PPID: 1, CreateTime: 5, CPU: 1.0, MemByte: 100 << 20},
	})

	tc := NewProcTableContent(vm)
	tc.SetCursorRow(1)

	expectedFG := []tcell.Color{
		tcell.ColorLightCyan,
		HighCPURed,
		tcell.ColorYellow,
		tcell.ColorWhite,
	}
	for i, wantFG := range expectedFG {
		cell := tc.GetCell(i+1, 0)
		fg, bg, attr := cell.SelectedStyle.Decompose()
		if fg != wantFG {
			t.Errorf("row %d: expected selected fg %v, got %v", i+1, wantFG, fg)
		}
		if bg != SelectedRowBg {
			t.Errorf("row %d: expected selected bg %v, got %v", i+1, SelectedRowBg, bg)
		}
		if attr&tcell.AttrBold == 0 {
			t.Errorf("row %d: expected bold attribute on selected row", i+1)
		}
	}
	if !strings.Contains(tc.GetCell(1, 0).Text, "▶") || !strings.Contains(tc.GetCell(1, 0).Text, "[ ]") {
		t.Errorf("expected cursor unselected row to contain ▶ and [ ], got %q", tc.GetCell(1, 0).Text)
	}

	vm.ToggleSelect(0)
	selCell := tc.GetCell(1, 0)
	if !strings.Contains(selCell.Text, "[✓]") {
		t.Errorf("expected selected row to contain [✓], got %q", selCell.Text)
	}
	_, selBg, _ := selCell.SelectedStyle.Decompose()
	if selBg != MultiSelectCursorBg {
		t.Errorf("expected cursor+selected bg %v, got %v", MultiSelectCursorBg, selBg)
	}
	vm.ToggleSelect(0)
	if !strings.Contains(tc.GetCell(1, 0).Text, "[ ]") {
		t.Errorf("expected unselected row after second toggle to contain [ ], got %q", tc.GetCell(1, 0).Text)
	}
}

func TestFreezeOrderKeepsRowOrderWhileUpdatingValues(t *testing.T) {
	vm := NewViewModel(false, i18n.NewI18n("ja"))
	vm.TreeMode = false
	vm.Update([]sys.RawProc{
		{Name: "alpha.exe", LowerName: "alpha.exe", PID: 1, CreateTime: 10, CPU: 5.0, MemByte: 300 << 20},
		{Name: "beta.exe", LowerName: "beta.exe", PID: 2, CreateTime: 20, CPU: 1.0, MemByte: 100 << 20},
	})

	vm.FreezeOrder = true
	vm.Update([]sys.RawProc{
		{Name: "alpha.exe", LowerName: "alpha.exe", PID: 1, CreateTime: 10, CPU: 2.0, MemByte: 50 << 20},
		{Name: "beta.exe", LowerName: "beta.exe", PID: 2, CreateTime: 20, CPU: 35.0, MemByte: 900 << 20},
		{Name: "gamma.exe", LowerName: "gamma.exe", PID: 3, CreateTime: 30, CPU: 90.0, MemByte: 1200 << 20},
	})

	if len(vm.Rows) != 3 {
		t.Fatalf("expected 3 rows, got %d", len(vm.Rows))
	}
	if vm.Rows[0].Name != "alpha.exe" || vm.Rows[1].Name != "beta.exe" || vm.Rows[2].Name != "gamma.exe" {
		t.Fatalf("expected frozen order [alpha, beta, gamma], got [%s, %s, %s]", vm.Rows[0].Name, vm.Rows[1].Name, vm.Rows[2].Name)
	}
	if vm.Rows[1].MemByte != 900<<20 || vm.Rows[1].CPU != 35.0 {
		t.Fatalf("expected beta.exe metrics updated while frozen, got mem=%d cpu=%.1f", vm.Rows[1].MemByte, vm.Rows[1].CPU)
	}

	vm.FreezeOrder = false
	vm.Rebuild()
	if vm.Rows[0].Name != "gamma.exe" || vm.Rows[1].Name != "beta.exe" || vm.Rows[2].Name != "alpha.exe" {
		t.Fatalf("expected unfrozen order [gamma, beta, alpha], got [%s, %s, %s]", vm.Rows[0].Name, vm.Rows[1].Name, vm.Rows[2].Name)
	}
}

func TestSplitAndFormatLaunchOptions(t *testing.T) {
	exe := `C:\Users\rikui\AppData\Local\Programs\Microsoft VS Code\Code.exe`
	cmd := `"C:\Users\rikui\AppData\Local\Programs\Microsoft VS Code\Code.exe" --type=utility --lang=ja --user-data-dir="C:\Users\rikui\AppData\Roaming\Code"`
	got := FormatLaunchOptions(exe, cmd, "（なし）")
	want := strings.Join([]string{
		"--type=utility",
		"--lang=ja",
		`--user-data-dir=C:\Users\rikui\AppData\Roaming\Code`,
	}, "\n")
	if got != want {
		t.Fatalf("unexpected formatted launch options:\ngot:\n%s\nwant:\n%s", got, want)
	}

	onlyExe := FormatLaunchOptions(exe, `"`+exe+`"`, "（なし）")
	if onlyExe != "（なし）" {
		t.Fatalf("expected empty label when no extra args, got %q", onlyExe)
	}
}

func TestScrollbarThumbAndTruncation(t *testing.T) {
	if _, _, show := CalcScrollbarThumb(0, 20, 10); show {
		t.Fatalf("scrollbar should not show when total <= visible")
	}
	top0, h0, show0 := CalcScrollbarThumb(0, 10, 100)
	if !show0 || top0 != 0 || h0 < 1 {
		t.Fatalf("unexpected top thumb: top=%d h=%d show=%v", top0, h0, show0)
	}
	topEnd, hEnd, showEnd := CalcScrollbarThumb(90, 10, 100)
	if !showEnd || topEnd+hEnd != 10 {
		t.Fatalf("expected bottom thumb to reach bottom edge: top=%d h=%d", topEnd, hEnd)
	}

	gotPlain := TruncatePlain("日本語のとても長いプロセス名とパス文字列", 16)
	if !strings.HasSuffix(gotPlain, "...") {
		t.Fatalf("expected ellipsis suffix, got %q", gotPlain)
	}
	if w := tview.TaggedStringWidth(tview.Escape(gotPlain)); w > 16 {
		t.Fatalf("truncated plain string exceeds max width 16: width=%d (%q)", w, gotPlain)
	}

	tagged := "[aqua]chrome.exe[white]（関連処理 18件を実行中 / ファイル: chrome.exe / [yellow]i[white] で詳細）"
	gotTagged := TruncateTagged(tagged, 30)
	if !strings.HasSuffix(gotTagged, "...") {
		t.Fatalf("expected ellipsis suffix on tagged string, got %q", gotTagged)
	}
	if w := tview.TaggedStringWidth(gotTagged); w > 30 {
		t.Fatalf("truncated tagged string exceeds max width 30: width=%d (%q)", w, gotTagged)
	}
}
