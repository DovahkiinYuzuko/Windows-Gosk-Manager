//go:build !windows

package sys

import (
	"errors"
	"image"
)

func ExtractExeIcon(string) image.Image { return nil }

func ExtractExeIconDetailed(string) (image.Image, string, error) {
	return nil, "", errors.New("icon extraction is only supported on Windows")
}
