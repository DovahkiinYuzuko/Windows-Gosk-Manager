package ui

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/rivo/tview"

	"windows-gosk-manager/internal/i18n"
	"windows-gosk-manager/internal/sys"
)

type SortCol int

const (
	ColName SortCol = iota
	ColPID
	ColPPID
	ColCPU
	ColMem
	ColThreads
)

type SortKey struct {
	Col  SortCol
	Desc bool
}

type RowID string

// 誤終了するとBSODやシステム不安定を招くWindows必須プロセス群
var protectedProcesses = map[string]struct{}{
	"system":             {},
	"registry":           {},
	"memory compression": {},
	"secure system":      {},
	"smss.exe":           {},
	"csrss.exe":          {},
	"wininit.exe":        {},
	"winlogon.exe":       {},
	"lsass.exe":          {},
	"lsaiso.exe":         {},
	"services.exe":       {},
	"svchost.exe":        {},
	"dwm.exe":            {},
	"fontdrvhost.exe":    {},
	"sihost.exe":         {},
}

func isProtectedProcess(lowerName string) bool {
	_, ok := protectedProcesses[lowerName]
	return ok
}

func makeProcRowID(pid int32, createTime int64) RowID {
	return RowID("pid:" + strconv.Itoa(int(pid)) + ":" + strconv.FormatInt(createTime, 10))
}

// DisplayRow は画面表示用の1行を表す。
// 描画時の fmt.Sprintf を排除するため、データ更新時に各列の文字列を事前整形しておく。
type DisplayRow struct {
	ID          RowID
	Name        string
	LowerName   string
	DisplayName string

	// 事前フォーマット済みの表示文字列（tview.Escape適用済み）
	NameEscaped string
	PIDText     string
	PPIDText    string
	CPUText     string
	MemText     string
	ThreadsText string

	MemberPIDs []int32
	PID        int32
	PPID       int32
	CreateTime int64
	CPU        float64
	MemByte    uint64
	Threads    uint32
	ChildCount int
	Indent     int
	IsGroup    bool
	Expanded   bool
}

type ViewModel struct {
	Tr          *i18n.I18n
	DebugMode   bool
	TreeMode    bool
	FreezeOrder bool
	Filter      string
	SortKeys    []SortKey
	Expanded    map[RowID]bool
	Selected    map[RowID]bool
	AnchorRow   int
	Rows        []DisplayRow

	lastRaw []sys.RawProc
	byPID   map[int32]sys.RawProc
	childOf map[int32][]int32
	visible map[RowID]struct{}
}

func NewViewModel(debugMode bool, tr *i18n.I18n) *ViewModel {
	if tr == nil {
		tr = i18n.NewI18n("en")
	}
	return &ViewModel{
		Tr:        tr,
		DebugMode: debugMode,
		TreeMode:  true,
		SortKeys:  []SortKey{{Col: ColMem, Desc: true}},
		Expanded:  make(map[RowID]bool, 32),
		Selected:  make(map[RowID]bool, 32),
		AnchorRow: -1,
		byPID:     make(map[int32]sys.RawProc, 512),
		childOf:   make(map[int32][]int32, 256),
		visible:   make(map[RowID]struct{}, 512),
	}
}

// ActiveCols は通常モード（3列）と --debug モード（6列）の表示列を返す。
func (vm *ViewModel) ActiveCols() []SortCol {
	if vm.DebugMode {
		return []SortCol{ColName, ColPID, ColPPID, ColCPU, ColMem, ColThreads}
	}
	return []SortCol{ColName, ColCPU, ColMem}
}

func defaultDesc(col SortCol) bool {
	return col == ColCPU || col == ColMem || col == ColThreads
}

func (vm *ViewModel) ToggleSort(col SortCol, secondary bool) {
	if !secondary {
		if len(vm.SortKeys) > 0 && vm.SortKeys[0].Col == col {
			vm.SortKeys[0].Desc = !vm.SortKeys[0].Desc
			return
		}
		vm.SortKeys = []SortKey{{Col: col, Desc: defaultDesc(col)}}
		return
	}
	for i := range vm.SortKeys {
		if vm.SortKeys[i].Col == col {
			vm.SortKeys[i].Desc = !vm.SortKeys[i].Desc
			return
		}
	}
	vm.SortKeys = append(vm.SortKeys, SortKey{Col: col, Desc: defaultDesc(col)})
}

func (vm *ViewModel) SortBadge(col SortCol) string {
	for i, k := range vm.SortKeys {
		if k.Col == col {
			arrow := "▲"
			if k.Desc {
				arrow = "▼"
			}
			if len(vm.SortKeys) == 1 {
				return " " + arrow
			}
			return fmt.Sprintf(" %s%d", arrow, i+1)
		}
	}
	return ""
}

func (vm *ViewModel) ToggleExpand(rowIdx int) bool {
	if rowIdx < 0 || rowIdx >= len(vm.Rows) {
		return false
	}
	r := vm.Rows[rowIdx]
	if !r.IsGroup {
		return false
	}
	vm.Expanded[r.ID] = !vm.Expanded[r.ID]
	vm.Rebuild()
	return true
}

func (vm *ViewModel) ToggleSelect(rowIdx int) {
	if rowIdx < 0 || rowIdx >= len(vm.Rows) {
		return
	}
	id := vm.Rows[rowIdx].ID
	if vm.Selected[id] {
		delete(vm.Selected, id)
	} else {
		vm.Selected[id] = true
	}
	vm.AnchorRow = rowIdx
}

func (vm *ViewModel) SelectRange(toIdx int) {
	if len(vm.Rows) == 0 || toIdx < 0 || toIdx >= len(vm.Rows) {
		return
	}
	from := vm.AnchorRow
	if from < 0 || from >= len(vm.Rows) {
		from = toIdx
	}
	lo, hi := min(from, toIdx), max(from, toIdx)
	for i := lo; i <= hi; i++ {
		vm.Selected[vm.Rows[i].ID] = true
	}
}

func (vm *ViewModel) ClearSelection() {
	clear(vm.Selected)
	vm.AnchorRow = -1
}

func (vm *ViewModel) FindRowByID(id RowID) int {
	if id == "" {
		return -1
	}
	for i := range vm.Rows {
		if vm.Rows[i].ID == id {
			return i
		}
	}
	return -1
}

// SetRaw は最新の生プロセス一覧をセットする（Rebuildは呼び出し側で1回だけ実行する）。
func (vm *ViewModel) SetRaw(procs []sys.RawProc) {
	vm.lastRaw = procs
}

func (vm *ViewModel) Update(procs []sys.RawProc) {
	vm.lastRaw = procs
	vm.Rebuild()
}

func (vm *ViewModel) Rebuild() {
	var prevOrder map[RowID]int
	if vm.FreezeOrder && len(vm.Rows) > 0 {
		prevOrder = make(map[RowID]int, len(vm.Rows))
		for i := range vm.Rows {
			prevOrder[vm.Rows[i].ID] = i
		}
	}

	procs := vm.lastRaw
	clear(vm.byPID)
	for k, s := range vm.childOf {
		vm.childOf[k] = s[:0]
	}

	for _, p := range procs {
		if p.LowerName == "" && p.Name != "" {
			p.LowerName = strings.ToLower(p.Name)
		}
		vm.byPID[p.PID] = p
	}
	for _, p := range procs {
		if p.PPID > 0 && p.PPID != p.PID {
			if parent, ok := vm.byPID[p.PPID]; ok {
				// PID再利用による誤親子リンクを防ぐため、親の生成時刻 <= 子の生成時刻 のみ張る
				if parent.CreateTime == 0 || p.CreateTime == 0 || parent.CreateTime <= p.CreateTime {
					vm.childOf[p.PPID] = append(vm.childOf[p.PPID], p.PID)
				}
			}
		}
	}

	flt := strings.ToLower(strings.TrimSpace(vm.Filter))
	if !vm.TreeMode {
		vm.Rows = vm.buildFlat(procs, flt, prevOrder)
	} else {
		vm.Rows = vm.buildTree(procs, flt, prevOrder)
	}

	clear(vm.visible)
	for i := range vm.Rows {
		vm.visible[vm.Rows[i].ID] = struct{}{}
	}
	for id := range vm.Selected {
		if _, ok := vm.visible[id]; !ok {
			delete(vm.Selected, id)
		}
	}
}

func (vm *ViewModel) matchesFilter(p sys.RawProc, flt string) bool {
	if flt == "" {
		return true
	}
	lower := p.LowerName
	if lower == "" {
		lower = strings.ToLower(p.Name)
	}
	if strings.Contains(lower, flt) {
		return true
	}
	return strings.Contains(strconv.Itoa(int(p.PID)), flt)
}

func formatMem(b uint64, debugMode bool) string {
	mb := float64(b) / (1024 * 1024)
	if debugMode {
		return fmt.Sprintf("%7.1f MB", mb)
	}
	if mb >= 1024 {
		return fmt.Sprintf("%5.1f GB", mb/1024)
	}
	return fmt.Sprintf("%5.0f MB", mb)
}

func (vm *ViewModel) populateFormatted(r *DisplayRow) {
	r.NameEscaped = tview.Escape(r.DisplayName)
	if r.IsGroup {
		r.PIDText = "~" + strconv.Itoa(int(r.PID))
	} else {
		r.PIDText = strconv.Itoa(int(r.PID))
	}
	r.PPIDText = strconv.Itoa(int(r.PPID))
	r.CPUText = fmt.Sprintf("%5.1f%%", r.CPU)
	r.MemText = formatMem(r.MemByte, vm.DebugMode)
	r.ThreadsText = strconv.FormatUint(uint64(r.Threads), 10)
}

func (vm *ViewModel) buildFlat(procs []sys.RawProc, flt string, prevOrder map[RowID]int) []DisplayRow {
	rows := vm.Rows[:0]
	for _, p := range procs {
		if !vm.matchesFilter(p, flt) {
			continue
		}
		lower := p.LowerName
		if lower == "" {
			lower = strings.ToLower(p.Name)
		}
		r := DisplayRow{
			ID:          makeProcRowID(p.PID, p.CreateTime),
			PID:         p.PID,
			PPID:        p.PPID,
			CreateTime:  p.CreateTime,
			Name:        p.Name,
			LowerName:   lower,
			DisplayName: p.Name,
			CPU:         p.CPU,
			MemByte:     p.MemByte,
			Threads:     p.Threads,
			MemberPIDs:  []int32{p.PID},
		}
		vm.populateFormatted(&r)
		rows = append(rows, r)
	}
	vm.sortRowsWithOrder(rows, prevOrder)
	return rows
}

type groupNode struct {
	row      DisplayRow
	children []sys.RawProc
}

func (vm *ViewModel) buildTree(procs []sys.RawProc, flt string, prevOrder map[RowID]int) []DisplayRow {
	rootsByName := make(map[string][]sys.RawProc, len(procs)/2+1)
	for _, p := range procs {
		parent, hasParent := vm.byPID[p.PPID]
		sameParentTime := parent.CreateTime == 0 || p.CreateTime == 0 || parent.CreateTime <= p.CreateTime
		if hasParent && p.PPID != p.PID && sameParentTime && strings.EqualFold(parent.Name, p.Name) {
			continue
		}
		key := p.LowerName
		if key == "" {
			key = strings.ToLower(p.Name)
		}
		rootsByName[key] = append(rootsByName[key], p)
	}

	groups := make([]groupNode, 0, len(rootsByName))
	for key, roots := range rootsByName {
		memberSet := make(map[int32]sys.RawProc, len(roots))
		var collect func(pid int32)
		collect = func(pid int32) {
			if _, seen := memberSet[pid]; seen {
				return
			}
			p, ok := vm.byPID[pid]
			if !ok {
				return
			}
			memberSet[pid] = p
			for _, chPID := range vm.childOf[pid] {
				if ch, ok := vm.byPID[chPID]; ok && strings.EqualFold(ch.Name, p.Name) {
					collect(chPID)
				}
			}
		}
		for _, r := range roots {
			collect(r.PID)
		}

		members := make([]sys.RawProc, 0, len(memberSet))
		matched := flt == ""
		for _, m := range memberSet {
			members = append(members, m)
			if !matched && vm.matchesFilter(m, flt) {
				matched = true
			}
		}
		if !matched {
			continue
		}

		if len(members) == 1 {
			m := members[0]
			r := DisplayRow{
				ID:          makeProcRowID(m.PID, m.CreateTime),
				PID:         m.PID,
				PPID:        m.PPID,
				CreateTime:  m.CreateTime,
				Name:        m.Name,
				LowerName:   key,
				DisplayName: m.Name,
				CPU:         m.CPU,
				MemByte:     m.MemByte,
				Threads:     m.Threads,
				MemberPIDs:  []int32{m.PID},
			}
			vm.populateFormatted(&r)
			groups = append(groups, groupNode{row: r})
			continue
		}

		var sumCPU float64
		var sumMem uint64
		var sumThr uint32
		pids := make([]int32, 0, len(members))
		rep := roots[0]
		for _, m := range members {
			sumCPU += m.CPU
			sumMem += m.MemByte
			sumThr += m.Threads
			pids = append(pids, m.PID)
			if m.PID < rep.PID {
				rep = m
			}
		}
		if sumCPU > 100 {
			sumCPU = 100
		}

		id := RowID("grp:" + key)
		expanded := vm.Expanded[id] || flt != ""
		glyph := "▸"
		if expanded {
			glyph = "▾"
		}
		dispName := fmt.Sprintf("%s %s", glyph, vm.Tr.Tf("group.count", rep.Name, len(members)))
		if vm.DebugMode {
			dispName = fmt.Sprintf("%s %s (%d)", glyph, rep.Name, len(members))
		}
		r := DisplayRow{
			ID:          id,
			PID:         rep.PID,
			PPID:        rep.PPID,
			CreateTime:  rep.CreateTime,
			Name:        rep.Name,
			LowerName:   key,
			DisplayName: dispName,
			CPU:         sumCPU,
			MemByte:     sumMem,
			Threads:     sumThr,
			IsGroup:     true,
			Expanded:    expanded,
			ChildCount:  len(members),
			MemberPIDs:  pids,
		}
		vm.populateFormatted(&r)
		groups = append(groups, groupNode{row: r, children: members})
	}

	if len(prevOrder) == 0 {
		slices.SortFunc(groups, func(a, b groupNode) int {
			return vm.compareRow(a.row, b.row)
		})
	} else {
		slices.SortFunc(groups, func(a, b groupNode) int {
			ia, oka := prevOrder[a.row.ID]
			ib, okb := prevOrder[b.row.ID]
			if oka && okb {
				return cmp.Compare(ia, ib)
			}
			if oka {
				return -1
			}
			if okb {
				return 1
			}
			return vm.compareRow(a.row, b.row)
		})
	}

	out := vm.Rows[:0]
	for _, g := range groups {
		out = append(out, g.row)
		if g.row.IsGroup && g.row.Expanded {
			childRows := make([]DisplayRow, 0, len(g.children))
			for _, m := range g.children {
				if flt != "" && !vm.matchesFilter(m, flt) {
					continue
				}
				r := DisplayRow{
					ID:          makeProcRowID(m.PID, m.CreateTime),
					PID:         m.PID,
					PPID:        m.PPID,
					CreateTime:  m.CreateTime,
					Name:        m.Name,
					LowerName:   g.row.LowerName,
					DisplayName: "  └ " + m.Name,
					CPU:         m.CPU,
					MemByte:     m.MemByte,
					Threads:     m.Threads,
					Indent:      1,
					MemberPIDs:  []int32{m.PID},
				}
				vm.populateFormatted(&r)
				childRows = append(childRows, r)
			}
			vm.sortRowsWithOrder(childRows, prevOrder)
			out = append(out, childRows...)
		}
	}
	return out
}

func (vm *ViewModel) sortRows(rows []DisplayRow) {
	slices.SortFunc(rows, vm.compareRow)
}

func (vm *ViewModel) sortRowsWithOrder(rows []DisplayRow, prevOrder map[RowID]int) {
	if len(prevOrder) == 0 {
		vm.sortRows(rows)
		return
	}
	slices.SortFunc(rows, func(a, b DisplayRow) int {
		ia, oka := prevOrder[a.ID]
		ib, okb := prevOrder[b.ID]
		if oka && okb {
			return cmp.Compare(ia, ib)
		}
		if oka {
			return -1
		}
		if okb {
			return 1
		}
		return vm.compareRow(a, b)
	})
}

func (vm *ViewModel) compareRow(a, b DisplayRow) int {
	for _, k := range vm.SortKeys {
		var c int
		switch k.Col {
		case ColName:
			c = strings.Compare(a.LowerName, b.LowerName)
		case ColPID:
			c = cmp.Compare(a.PID, b.PID)
		case ColPPID:
			c = cmp.Compare(a.PPID, b.PPID)
		case ColCPU:
			c = cmp.Compare(a.CPU, b.CPU)
		case ColMem:
			c = cmp.Compare(a.MemByte, b.MemByte)
		case ColThreads:
			c = cmp.Compare(a.Threads, b.Threads)
		}
		if c != 0 {
			if k.Desc {
				return -c
			}
			return c
		}
	}
	if c := strings.Compare(a.LowerName, b.LowerName); c != 0 {
		return c
	}
	return cmp.Compare(a.PID, b.PID)
}

type KillResolution struct {
	Targets          []sys.KillTarget
	Labels           []string
	SkippedProtected []string
	IsGroupAction    bool
}

// ResolveKillTargets は保護プロセスを除外しつつ、終了対象 (PID, CreateTime) を解決する。
func (vm *ViewModel) ResolveKillTargets(cursorIdx int, treeKill bool) KillResolution {
	var res KillResolution
	var targetRows []DisplayRow
	if len(vm.Selected) > 0 {
		for i := range vm.Rows {
			if vm.Selected[vm.Rows[i].ID] {
				targetRows = append(targetRows, vm.Rows[i])
			}
		}
	} else if cursorIdx >= 0 && cursorIdx < len(vm.Rows) {
		targetRows = []DisplayRow{vm.Rows[cursorIdx]}
	}
	if len(targetRows) == 0 {
		return res
	}

	pidSet := make(map[int32]struct{})
	visited := make(map[int32]struct{})
	protectedSeen := make(map[string]struct{})

	recordProtected := func(name string) {
		if _, ok := protectedSeen[name]; !ok {
			protectedSeen[name] = struct{}{}
			res.SkippedProtected = append(res.SkippedProtected, name)
		}
	}

	addPID := func(pid int32) bool {
		if _, exists := pidSet[pid]; exists {
			return false
		}
		p, ok := vm.byPID[pid]
		if ok && isProtectedProcess(p.LowerName) {
			recordProtected(p.Name)
			return false
		}
		pidSet[pid] = struct{}{}
		res.Targets = append(res.Targets, sys.KillTarget{
			PID:        pid,
			CreateTime: p.CreateTime,
			Label:      p.Name,
		})
		return true
	}

	var addSubtree func(pid int32)
	addSubtree = func(pid int32) {
		// 循環PPIDによる無限再帰を防ぐため、再帰前に訪問済み記録する
		if _, seen := visited[pid]; seen {
			return
		}
		visited[pid] = struct{}{}
		for _, ch := range vm.childOf[pid] {
			addSubtree(ch)
		}
		addPID(pid)
	}

	for _, r := range targetRows {
		if isProtectedProcess(r.LowerName) {
			recordProtected(r.Name)
			continue
		}
		if r.IsGroup {
			res.IsGroupAction = true
			before := len(res.Targets)
			for _, pid := range r.MemberPIDs {
				if treeKill {
					addSubtree(pid)
				} else {
					addPID(pid)
				}
			}
			added := len(res.Targets) - before
			if added > 0 {
				res.Labels = append(res.Labels, vm.Tr.Tf("kill.label.group", r.Name, added))
			}
		} else {
			if treeKill {
				before := len(res.Targets)
				addSubtree(r.PID)
				added := len(res.Targets) - before
				if added > 1 {
					res.IsGroupAction = true
					res.Labels = append(res.Labels, vm.Tr.Tf("kill.label.tree", r.Name, added-1))
				} else if added == 1 {
					if vm.DebugMode {
						res.Labels = append(res.Labels, fmt.Sprintf("%s (PID:%d)", r.Name, r.PID))
					} else {
						res.Labels = append(res.Labels, r.Name)
					}
				}
			} else if addPID(r.PID) {
				if vm.DebugMode {
					res.Labels = append(res.Labels, fmt.Sprintf("%s (PID:%d)", r.Name, r.PID))
				} else {
					res.Labels = append(res.Labels, r.Name)
				}
			}
		}
	}
	return res
}
