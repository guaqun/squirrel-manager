//go:build darwin

package rime

import (
	"context"
	"errors"
	"fmt"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// ExtractDesktopWallpaperPalette reads the current macOS desktop wallpaper image,
// extracts its dominant accent color, and generates a Light/Dark ThemePalette pair.
func ExtractDesktopWallpaperPalette(ctx context.Context) (WallpaperPaletteResult, error) {
	wpPath, err := currentDesktopWallpaperPath()
	if err != nil {
		return WallpaperPaletteResult{}, err
	}
	img, err := decodeWallpaperImage(ctx, wpPath)
	if err != nil {
		return WallpaperPaletteResult{}, err
	}
	light, dark, accent := GeneratePalettesFromImage(img)
	return WallpaperPaletteResult{
		WallpaperPath: wpPath,
		AccentHex:     accent,
		Light:         light,
		Dark:          dark,
	}, nil
}

func currentDesktopWallpaperPath() (string, error) {
	if err := initDarwinFrameworks(); err != nil {
		return "", fmt.Errorf("初始化系统框架失败: %w", err)
	}
	_, _ = purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_LAZY|purego.RTLD_GLOBAL)

	var wpPath string
	ok := runOnMainWithTimeout(2*time.Second, func() {
		wsCls := objc.GetClass("NSWorkspace")
		scCls := objc.GetClass("NSScreen")
		if wsCls == 0 || scCls == 0 {
			return
		}
		ws := objc.ID(wsCls).Send(objc.RegisterName("sharedWorkspace"))
		screen := objc.ID(scCls).Send(objc.RegisterName("mainScreen"))
		if ws == 0 || screen == 0 {
			return
		}
		urlObj := ws.Send(objc.RegisterName("desktopImageURLForScreen:"), screen)
		if urlObj == 0 {
			return
		}
		pathObj := urlObj.Send(objc.RegisterName("path"))
		if pathObj == 0 {
			return
		}
		wpPath = cfStringToGo(uintptr(pathObj))
	})
	if !ok {
		return "", errors.New("读取当前桌面壁纸超时，请重试")
	}
	wpPath = strings.TrimSpace(wpPath)
	if wpPath == "" {
		return "", errors.New("未能读取当前桌面壁纸路径（可能使用了纯色或动态壁纸）")
	}
	info, err := os.Stat(wpPath)
	if err != nil {
		return "", fmt.Errorf("桌面壁纸文件不可访问（%s）: %w", filepath.Base(wpPath), err)
	}
	if info.IsDir() {
		return "", errors.New("当前桌面壁纸为文件夹或动态壁纸包，暂不支持直接取色，请切换为静态图片壁纸后重试")
	}
	return wpPath, nil
}

func decodeWallpaperImage(ctx context.Context, wpPath string) (image.Image, error) {
	// Fast path: directly decode PNG/JPEG in Go
	ext := strings.ToLower(filepath.Ext(wpPath))
	if ext == ".png" || ext == ".jpg" || ext == ".jpeg" {
		if f, err := os.Open(wpPath); err == nil {
			img, _, decErr := image.Decode(f)
			_ = f.Close()
			if decErr == nil {
				return img, nil
			}
		}
	}

	// Fallback: convert HEIC/TIFF/WebP/etc. to a small 256px PNG via macOS built-in `sips`
	tmpDir, err := os.MkdirTemp("", "squirrel-wp-*")
	if err != nil {
		return nil, fmt.Errorf("创建临时目录失败: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	outPNG := filepath.Join(tmpDir, "wallpaper.png")
	cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, "/usr/bin/sips", "-s", "format", "png", "-Z", "256", wpPath, "--out", outPNG)
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("转换壁纸图片失败（%s）: %w (%s)", filepath.Base(wpPath), err, strings.TrimSpace(string(out)))
	}
	f, err := os.Open(outPNG)
	if err != nil {
		return nil, fmt.Errorf("打开转换后的壁纸失败: %w", err)
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("解析壁纸像素失败: %w", err)
	}
	return img, nil
}
