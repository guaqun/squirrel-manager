//go:build !darwin

package rime

import (
	"context"
	"errors"
)

func ExtractDesktopWallpaperPalette(_ context.Context) (WallpaperPaletteResult, error) {
	return WallpaperPaletteResult{}, errors.New("当前平台暂不支持桌面壁纸取色")
}
