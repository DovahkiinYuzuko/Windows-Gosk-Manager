//go:build windows

package sys

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	shgfiIcon      = 0x000000100
	shgfiLargeIcon = 0x000000000
	biRGB          = 0
	dibRGBColors   = 0
)

var (
	modShell32Icon    = windows.NewLazySystemDLL("shell32.dll")
	procExtractIconEx = modShell32Icon.NewProc("ExtractIconExW")
	procSHGetFileInfo = modShell32Icon.NewProc("SHGetFileInfoW")

	modUser32Icon   = windows.NewLazySystemDLL("user32.dll")
	procDestroyIcon = modUser32Icon.NewProc("DestroyIcon")
	procGetIconInfo = modUser32Icon.NewProc("GetIconInfo")
	procGetDC       = modUser32Icon.NewProc("GetDC")
	procReleaseDC   = modUser32Icon.NewProc("ReleaseDC")

	modGdi32Icon     = windows.NewLazySystemDLL("gdi32.dll")
	procGetObjectW   = modGdi32Icon.NewProc("GetObjectW")
	procGetDIBits    = modGdi32Icon.NewProc("GetDIBits")
	procDeleteObject = modGdi32Icon.NewProc("DeleteObject")
)

type iconInfo struct {
	FIcon    int32
	XHotspot uint32
	YHotspot uint32
	HbmMask  uintptr
	HbmColor uintptr
}

type winBitmap struct {
	Type       int32
	Width      int32
	Height     int32
	WidthBytes int32
	Planes     uint16
	BitsPixel  uint16
	Bits       uintptr
}

type bitmapInfoHeader struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

type bitmapInfo struct {
	Header bitmapInfoHeader
	Colors [3]uint32
}

type shFileInfoW struct {
	HIcon       uintptr
	IIcon       int32
	Attributes  uint32
	DisplayName [windows.MAX_PATH]uint16
	TypeName    [80]uint16
}

type iconCacheEntry struct {
	img    image.Image
	source string
	err    error
}

var (
	iconCacheMu sync.Mutex
	iconCache   = make(map[string]iconCacheEntry, 64)
)

// ExtractExeIcon は実行ファイルからアプリアイコンを取得して返す。
func ExtractExeIcon(exePath string) image.Image {
	img, _, _ := ExtractExeIconDetailed(exePath)
	return img
}

// ExtractExeIconDetailed は実行ファイルからアプリアイコンを取得し、
// 取得元（ExtractIconExW / SHGetFileInfoW）と失敗理由も併せて返す。
func ExtractExeIconDetailed(exePath string) (image.Image, string, error) {
	if exePath == "" || exePath == "-" {
		return nil, "", errors.New("executable path unavailable")
	}
	key := strings.ToLower(exePath)

	iconCacheMu.Lock()
	if entry, ok := iconCache[key]; ok {
		iconCacheMu.Unlock()
		return entry.img, entry.source, entry.err
	}
	iconCacheMu.Unlock()

	img, src, err := extractExeIconUncached(exePath)

	iconCacheMu.Lock()
	if len(iconCache) > 256 {
		clear(iconCache)
	}
	iconCache[key] = iconCacheEntry{img: img, source: src, err: err}
	iconCacheMu.Unlock()
	return img, src, err
}

func extractExeIconUncached(exePath string) (image.Image, string, error) {
	if procGetIconInfo.Find() != nil || procGetDIBits.Find() != nil || procGetObjectW.Find() != nil {
		return nil, "", errors.New("required Win32 GDI/User32 API unavailable")
	}
	p, err := windows.UTF16PtrFromString(exePath)
	if err != nil {
		return nil, "", fmt.Errorf("UTF16 path conversion failed: %w", err)
	}

	var reasons []string

	// 1. ExtractIconExW を試す
	if procExtractIconEx.Find() == nil {
		var hIcon uintptr
		n, _, callErr := procExtractIconEx.Call(
			uintptr(unsafe.Pointer(p)),
			0,
			uintptr(unsafe.Pointer(&hIcon)),
			0,
			1,
		)
		if n != 0 && n != ^uintptr(0) && hIcon != 0 {
			img, convErr := hIconToRGBA(hIcon)
			procDestroyIcon.Call(hIcon)
			if convErr == nil && img != nil {
				return img, "ExtractIconExW", nil
			}
			reasons = append(reasons, fmt.Sprintf("ExtractIconExW decode failed: %v", convErr))
		} else {
			reasons = append(reasons, fmt.Sprintf("ExtractIconExW returned %d (%v)", n, callErr))
		}
	} else {
		reasons = append(reasons, "ExtractIconExW unavailable")
	}

	// 2. フォールバック: SHGetFileInfoW(SHGFI_ICON | SHGFI_LARGEICON)
	if procSHGetFileInfo.Find() == nil {
		var shfi shFileInfoW
		r, _, callErr := procSHGetFileInfo.Call(
			uintptr(unsafe.Pointer(p)),
			0,
			uintptr(unsafe.Pointer(&shfi)),
			unsafe.Sizeof(shfi),
			shgfiIcon|shgfiLargeIcon,
		)
		if r != 0 && shfi.HIcon != 0 {
			img, convErr := hIconToRGBA(shfi.HIcon)
			procDestroyIcon.Call(shfi.HIcon)
			if convErr == nil && img != nil {
				return img, "SHGetFileInfoW", nil
			}
			reasons = append(reasons, fmt.Sprintf("SHGetFileInfoW decode failed: %v", convErr))
		} else {
			reasons = append(reasons, fmt.Sprintf("SHGetFileInfoW returned %d (%v)", r, callErr))
		}
	} else {
		reasons = append(reasons, "SHGetFileInfoW unavailable")
	}

	return nil, "", errors.New(strings.Join(reasons, "; "))
}

func hIconToRGBA(hIcon uintptr) (image.Image, error) {
	var ii iconInfo
	if r, _, err := procGetIconInfo.Call(hIcon, uintptr(unsafe.Pointer(&ii))); r == 0 {
		return nil, fmt.Errorf("GetIconInfo failed: %v", err)
	}
	if ii.HbmMask != 0 {
		defer procDeleteObject.Call(ii.HbmMask)
	}
	if ii.HbmColor != 0 {
		defer procDeleteObject.Call(ii.HbmColor)
	}

	hdc, _, err := procGetDC.Call(0)
	if hdc == 0 {
		return nil, fmt.Errorf("GetDC failed: %v", err)
	}
	defer procReleaseDC.Call(0, hdc)

	// モノクロアイコン（HbmColor == 0, HbmMask のみ）対応
	if ii.HbmColor == 0 {
		if ii.HbmMask == 0 {
			return nil, errors.New("icon has neither color nor mask bitmap")
		}
		var bm winBitmap
		if r, _, gErr := procGetObjectW.Call(ii.HbmMask, unsafe.Sizeof(bm), uintptr(unsafe.Pointer(&bm))); r == 0 {
			return nil, fmt.Errorf("GetObjectW(mask) failed: %v", gErr)
		}
		w := int(bm.Width)
		fullH := int(bm.Height)
		h := fullH / 2
		if w <= 0 || h <= 0 || w > 256 || h > 256 {
			return nil, fmt.Errorf("invalid monochrome icon dimensions %dx%d", w, fullH)
		}
		maskPixels, mErr := readDIB32(hdc, ii.HbmMask, w, fullH)
		if mErr != nil {
			return nil, fmt.Errorf("GetDIBits(monochrome mask) failed: %w", mErr)
		}
		return composeMonochromeIcon(w, h, maskPixels)
	}

	var bm winBitmap
	if r, _, gErr := procGetObjectW.Call(ii.HbmColor, unsafe.Sizeof(bm), uintptr(unsafe.Pointer(&bm))); r == 0 {
		return nil, fmt.Errorf("GetObjectW(color) failed: %v", gErr)
	}
	w, h := int(bm.Width), int(bm.Height)
	if w <= 0 || h <= 0 || w > 256 || h > 256 {
		return nil, fmt.Errorf("invalid icon dimensions %dx%d", w, h)
	}

	pixels, pErr := readDIB32(hdc, ii.HbmColor, w, h)
	if pErr != nil {
		return nil, fmt.Errorf("GetDIBits(color) failed: %w", pErr)
	}

	hasAlpha := false
	for i := 3; i < len(pixels); i += 4 {
		if pixels[i] != 0 {
			hasAlpha = true
			break
		}
	}

	var maskPixels []byte
	if !hasAlpha && ii.HbmMask != 0 {
		if mp, mErr := readDIB32(hdc, ii.HbmMask, w, h); mErr == nil {
			maskPixels = mp
		}
	}

	img := image.NewRGBA(image.Rect(0, 0, w, h))
	// モーダルのダークスレート背景 rgb(28,34,46) へアルファ合成する
	const bgR, bgG, bgB = 28, 34, 46
	visiblePixels := 0

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			off := (y*w + x) * 4
			b := int(pixels[off])
			g := int(pixels[off+1])
			r := int(pixels[off+2])
			a := int(pixels[off+3])

			if !hasAlpha {
				if maskPixels != nil {
					// ANDマスク: 0(黒)=不透明, 255(白)=透過
					if maskPixels[off] == 0 {
						a = 255
					} else {
						a = 0
					}
				} else if r == 0 && g == 0 && b == 0 {
					a = 0
				} else {
					a = 255
				}
			}

			if a > 0 {
				visiblePixels++
			}
			outR := uint8(min(255, (r*a+bgR*(255-a))/255))
			outG := uint8(min(255, (g*a+bgG*(255-a))/255))
			outB := uint8(min(255, (b*a+bgB*(255-a))/255))
			img.SetRGBA(x, y, color.RGBA{R: outR, G: outG, B: outB, A: 255})
		}
	}

	if visiblePixels == 0 {
		return nil, errors.New("icon image is completely transparent")
	}
	return img, nil
}

func readDIB32(hdc, hBitmap uintptr, w, h int) ([]byte, error) {
	var bi bitmapInfo
	bi.Header.Size = uint32(unsafe.Sizeof(bi.Header))
	bi.Header.Width = int32(w)
	bi.Header.Height = -int32(h) // top-down DIB
	bi.Header.Planes = 1
	bi.Header.BitCount = 32
	bi.Header.Compression = biRGB

	pixels := make([]byte, w*h*4)
	lines, _, callErr := procGetDIBits.Call(
		hdc,
		hBitmap,
		0,
		uintptr(h),
		uintptr(unsafe.Pointer(&pixels[0])),
		uintptr(unsafe.Pointer(&bi)),
		dibRGBColors,
	)
	if lines == 0 {
		return nil, fmt.Errorf("GetDIBits returned 0 (%v)", callErr)
	}
	return pixels, nil
}

func composeMonochromeIcon(w, h int, maskPixels []byte) (image.Image, error) {
	const bgR, bgG, bgB = 28, 34, 46
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	visiblePixels := 0
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			andOff := (y*w + x) * 4
			xorOff := ((y+h)*w + x) * 4
			andWhite := maskPixels[andOff] != 0
			xorWhite := maskPixels[xorOff] != 0
			switch {
			case !andWhite && !xorWhite:
				img.SetRGBA(x, y, color.RGBA{R: 0, G: 0, B: 0, A: 255})
				visiblePixels++
			case !andWhite && xorWhite:
				img.SetRGBA(x, y, color.RGBA{R: 255, G: 255, B: 255, A: 255})
				visiblePixels++
			case andWhite && xorWhite:
				img.SetRGBA(x, y, color.RGBA{R: 220, G: 220, B: 220, A: 255})
				visiblePixels++
			default:
				img.SetRGBA(x, y, color.RGBA{R: bgR, G: bgG, B: bgB, A: 255})
			}
		}
	}
	if visiblePixels == 0 {
		return nil, errors.New("monochrome icon is completely transparent")
	}
	return img, nil
}
