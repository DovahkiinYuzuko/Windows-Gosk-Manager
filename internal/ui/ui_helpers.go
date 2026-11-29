package ui

import (
	"path/filepath"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// CalcScrollbarThumb はスクロールバーのつまみ位置・高さと表示要否を計算する。
func CalcScrollbarThumb(offset, visible, total int) (thumbTop, thumbH int, show bool) {
	if visible <= 0 || total <= visible {
		return 0, 0, false
	}
	maxOffset := total - visible
	if offset < 0 {
		offset = 0
	} else if offset > maxOffset {
		offset = maxOffset
	}
	thumbH = (visible * visible) / total
	if thumbH < 1 {
		thumbH = 1
	}
	if thumbH > visible {
		thumbH = visible
	}
	trackRange := visible - thumbH
	if trackRange > 0 && maxOffset > 0 {
		thumbTop = (offset * trackRange) / maxOffset
	}
	return thumbTop, thumbH, true
}

// DrawVerticalScrollbar は指定領域の1列に軽量な縦スクロールバー（┃ / │）を描画する。
func DrawVerticalScrollbar(screen tcell.Screen, x, y, height, offset, total int, bg tcell.Color) {
	thumbTop, thumbH, show := CalcScrollbarThumb(offset, height, total)
	if !show {
		return
	}
	trackStyle := tcell.StyleDefault.Foreground(tcell.ColorDarkGray).Background(bg)
	thumbStyle := tcell.StyleDefault.Foreground(tcell.ColorLightCyan).Background(bg)
	for i := 0; i < height; i++ {
		if i >= thumbTop && i < thumbTop+thumbH {
			screen.SetContent(x, y+i, '┃', nil, thumbStyle)
		} else {
			screen.SetContent(x, y+i, '│', nil, trackStyle)
		}
	}
}

// SplitCommandLineArgs は Windows 形式のコマンドライン文字列をダブルクォート対応で引数単位に分割する。
func SplitCommandLineArgs(cmd string) []string {
	cmd = strings.TrimSpace(cmd)
	if cmd == "" || cmd == "-" {
		return nil
	}
	var (
		args    []string
		cur     strings.Builder
		inQuote bool
		hasTok  bool
	)
	for i := 0; i < len(cmd); i++ {
		ch := cmd[i]
		switch {
		case ch == '"':
			inQuote = !inQuote
			hasTok = true
		case (ch == ' ' || ch == '\t') && !inQuote:
			if hasTok {
				args = append(args, cur.String())
				cur.Reset()
				hasTok = false
			}
		default:
			cur.WriteByte(ch)
			hasTok = true
		}
	}
	if hasTok {
		args = append(args, cur.String())
	}
	return args
}

// FormatLaunchOptions は詳細モーダル向けにコマンドラインを見やすく1引数1行で整形する。
// 先頭引数が実行ファイルパスと重複する場合は省略し、ハイフン途中での不自然な改行を防ぐ。
func FormatLaunchOptions(exe, cmd, emptyLabel string) string {
	args := SplitCommandLineArgs(cmd)
	if len(args) == 0 {
		return emptyLabel
	}
	norm := func(p string) string {
		p = strings.Trim(strings.TrimSpace(p), `"`)
		p = strings.ReplaceAll(p, "/", `\`)
		return strings.ToLower(p)
	}
	start := 0
	if exe != "" && exe != "-" {
		nExe := norm(exe)
		nArg0 := norm(args[0])
		if nArg0 == nExe || strings.EqualFold(filepath.Base(nArg0), filepath.Base(nExe)) {
			start = 1
		}
	}
	rest := args[start:]
	if len(rest) == 0 {
		return emptyLabel
	}
	var b strings.Builder
	for i, a := range rest {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(tview.Escape(a))
	}
	return b.String()
}

// runeDisplayWidth は単一ルーンの端末表示幅を返す。
func runeDisplayWidth(r rune) int {
	if r >= 0x20 && r <= 0x7e {
		return 1
	}
	if r < 0x20 {
		return 0
	}
	return tview.TaggedStringWidth(tview.Escape(string(r)))
}

// TruncatePlain はプレーン文字列を指定表示幅に収まるよう "..." で自然に省略する。
func TruncatePlain(s string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	if tview.TaggedStringWidth(tview.Escape(s)) <= maxWidth {
		return s
	}
	if maxWidth <= 3 {
		return strings.Repeat(".", maxWidth)
	}
	limit := maxWidth - 3
	var b strings.Builder
	w := 0
	for _, r := range s {
		rw := runeDisplayWidth(r)
		if w+rw > limit {
			break
		}
		b.WriteRune(r)
		w += rw
	}
	b.WriteString("...")
	return b.String()
}

// TruncateTagged は tview の色タグ ([yellow] 等) を壊さずに指定表示幅へ "..." 省略する。
func TruncateTagged(s string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	if tview.TaggedStringWidth(s) <= maxWidth {
		return s
	}
	if maxWidth <= 3 {
		return strings.Repeat(".", maxWidth)
	}
	limit := maxWidth - 3
	var b strings.Builder
	w := 0
	runes := []rune(s)
	for i := 0; i < len(runes); {
		if runes[i] == '[' {
			end := -1
			for j := i + 1; j < len(runes); j++ {
				if runes[j] == ']' {
					end = j
					break
				}
			}
			if end != -1 {
				// tview.Escape が生成する "[text[]" 形式はリテラル文字として幅計算する
				if end > i+1 && runes[end-1] == '[' {
					lit := string(runes[i:end-1]) + "]"
					lw := tview.TaggedStringWidth(tview.Escape(lit))
					if w+lw > limit {
						break
					}
					b.WriteString(string(runes[i : end+1]))
					w += lw
					i = end + 1
					continue
				}
				// 色タグは表示幅0としてそのまま出力する
				b.WriteString(string(runes[i : end+1]))
				i = end + 1
				continue
			}
		}
		rw := runeDisplayWidth(runes[i])
		if w+rw > limit {
			break
		}
		b.WriteRune(runes[i])
		w += rw
		i++
	}
	b.WriteString("[white]...")
	return b.String()
}

// FloatingOverlay は背面のページを塗りつぶさずに子 Primitive を中央配置する軽量オーバーレイ。
type FloatingOverlay struct {
	child     tview.Primitive
	maxWidth  int
	maxHeight int
	x, y      int
	w, h      int
}

func NewFloatingOverlay(child tview.Primitive, maxWidth, maxHeight int) *FloatingOverlay {
	return &FloatingOverlay{
		child:     child,
		maxWidth:  maxWidth,
		maxHeight: maxHeight,
	}
}

func (o *FloatingOverlay) layoutChild() {
	cw := min(o.maxWidth, max(40, o.w-6))
	ch := min(o.maxHeight, max(12, o.h-4))
	if cw > o.w {
		cw = o.w
	}
	if ch > o.h {
		ch = o.h
	}
	cx := o.x + (o.w-cw)/2
	cy := o.y + (o.h-ch)/2
	o.child.SetRect(cx, cy, cw, ch)
}

func (o *FloatingOverlay) Draw(screen tcell.Screen) {
	o.layoutChild()
	o.child.Draw(screen)
}

func (o *FloatingOverlay) GetRect() (int, int, int, int) {
	return o.x, o.y, o.w, o.h
}

func (o *FloatingOverlay) SetRect(x, y, width, height int) {
	o.x, o.y, o.w, o.h = x, y, width, height
	o.layoutChild()
}

func (o *FloatingOverlay) InputHandler() func(event *tcell.EventKey, setFocus func(p tview.Primitive)) {
	return o.child.InputHandler()
}

func (o *FloatingOverlay) Focus(delegate func(p tview.Primitive)) {
	o.child.Focus(delegate)
}

func (o *FloatingOverlay) Blur() {
	o.child.Blur()
}

func (o *FloatingOverlay) HasFocus() bool {
	return o.child.HasFocus()
}

func (o *FloatingOverlay) MouseHandler() func(action tview.MouseAction, event *tcell.EventMouse, setFocus func(p tview.Primitive)) (consumed bool, capture tview.Primitive) {
	return func(action tview.MouseAction, event *tcell.EventMouse, setFocus func(p tview.Primitive)) (bool, tview.Primitive) {
		if handler := o.child.MouseHandler(); handler != nil {
			consumed, capture := handler(action, event, setFocus)
			if consumed {
				return true, capture
			}
		}
		// 背面テーブルへのクリック透過を防ぐ
		return true, nil
	}
}

func (o *FloatingOverlay) PasteHandler() func(pastedText string, setFocus func(p tview.Primitive)) {
	return o.child.PasteHandler()
}
