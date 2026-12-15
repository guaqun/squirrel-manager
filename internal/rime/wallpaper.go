package rime

import (
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"math"
)

// WallpaperPaletteResult holds the extracted accent color and derived Light/Dark themes from a desktop wallpaper.
type WallpaperPaletteResult struct {
	WallpaperPath string
	AccentHex     string
	Light         ThemePalette
	Dark          ThemePalette
}

// GeneratePalettesFromImage extracts a vibrant dominant accent color from an image and synthesizes
// a balanced Light + Dark ThemePalette pair with legible contrast.
func GeneratePalettesFromImage(img image.Image) (light, dark ThemePalette, accentHex string) {
	r, g, b := extractDominantAccentRGB(img)
	h, s, l := rgbToHSL(r, g, b)

	// Ensure accent has pleasant vibrancy and readable contrast against white text.
	accentS := math.Max(0.42, math.Min(0.85, s))
	lightAccentL := math.Max(0.36, math.Min(0.50, l))
	darkAccentL := math.Max(0.48, math.Min(0.62, l+0.08))

	ar, ag, ab := hslToRGB(h, accentS, lightAccentL)
	dar, dag, dab := hslToRGB(h, math.Min(0.88, accentS+0.05), darkAccentL)

	// Soft tinted surfaces
	lr, lg, lb := hslToRGB(h, math.Min(0.28, accentS*0.35), 0.98)
	lbr, lbg, lbb := hslToRGB(h, math.Min(0.25, accentS*0.35), 0.86)
	ltr, ltg, ltb := hslToRGB(h, math.Min(0.18, accentS*0.25), 0.18)
	lmr, lmg, lmb := hslToRGB(h, math.Min(0.16, accentS*0.22), 0.52)

	dr, dg, db := hslToRGB(h, math.Min(0.24, accentS*0.30), 0.14)
	dbr, dbg, dbb := hslToRGB(h, math.Min(0.26, accentS*0.32), 0.28)
	dtr, dtg, dtb := hslToRGB(h, math.Min(0.16, accentS*0.20), 0.93)
	dmr, dmg, dmb := hslToRGB(h, math.Min(0.15, accentS*0.20), 0.66)

	accentHex = formatRGB(ar, ag, ab)
	lightBack := "#F6" + formatRGBRaw(lr, lg, lb)
	darkBack := "#F5" + formatRGBRaw(dr, dg, db)

	light = ThemePalette{
		Name:                    "壁纸取色 Light",
		BackColor:               lightBack,
		BorderColor:             formatRGB(lbr, lbg, lbb),
		CandidateTextColor:      formatRGB(ltr, ltg, ltb),
		LabelColor:              formatRGB(lmr, lmg, lmb),
		CommentTextColor:        formatRGB(lmr, lmg, lmb),
		TextColor:               formatRGB(lmr, lmg, lmb),
		HilitedTextColor:        formatRGB(ltr, ltg, ltb),
		HilitedCandidateBack:    accentHex,
		HilitedCandidateText:    "#FFFFFF",
		HilitedCandidateLabel:   "#EAF2FF",
		HilitedCommentTextColor: "#F2F7FF",
		HilitedBackColor:        lightBack,
	}
	dark = ThemePalette{
		Name:                    "壁纸取色 Dark",
		BackColor:               darkBack,
		BorderColor:             formatRGB(dbr, dbg, dbb),
		CandidateTextColor:      formatRGB(dtr, dtg, dtb),
		LabelColor:              formatRGB(dmr, dmg, dmb),
		CommentTextColor:        formatRGB(dmr, dmg, dmb),
		TextColor:               formatRGB(dmr, dmg, dmb),
		HilitedTextColor:        formatRGB(dtr, dtg, dtb),
		HilitedCandidateBack:    formatRGB(dar, dag, dab),
		HilitedCandidateText:    "#FFFFFF",
		HilitedCandidateLabel:   "#E8F0FF",
		HilitedCommentTextColor: "#F0F5FF",
		HilitedBackColor:        darkBack,
	}
	return light, dark, accentHex
}

func extractDominantAccentRGB(img image.Image) (uint8, uint8, uint8) {
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 {
		return 0x00, 0x7A, 0xFF
	}

	// Quantize into 24 hue buckets weighted by saturation & mid-range luminance so vibrant wallpaper
	// tones win over washed-out gray/white/black regions.
	type bucket struct {
		weight float64
		rSum   float64
		gSum   float64
		bSum   float64
	}
	var buckets [24]bucket
	var fallbackR, fallbackG, fallbackB, fallbackCount float64

	stepX := maxInt(1, w/96)
	stepY := maxInt(1, h/96)
	for y := bounds.Min.Y; y < bounds.Max.Y; y += stepY {
		for x := bounds.Min.X; x < bounds.Max.X; x += stepX {
			cr, cg, cb, ca := img.At(x, y).RGBA()
			if ca < 0x8000 {
				continue
			}
			r := uint8(cr >> 8)
			g := uint8(cg >> 8)
			b := uint8(cb >> 8)
			fallbackR += float64(r)
			fallbackG += float64(g)
			fallbackB += float64(b)
			fallbackCount++

			hue, sat, lum := rgbToHSL(r, g, b)
			if sat < 0.14 || lum < 0.10 || lum > 0.92 {
				continue
			}
			idx := int(hue*24) % 24
			if idx < 0 {
				idx = 0
			}
			// Favor mid-lightness, saturated pixels
			lumWeight := 1.0 - math.Abs(lum-0.5)*1.4
			if lumWeight < 0.15 {
				lumWeight = 0.15
			}
			wt := sat * sat * lumWeight
			buckets[idx].weight += wt
			buckets[idx].rSum += float64(r) * wt
			buckets[idx].gSum += float64(g) * wt
			buckets[idx].bSum += float64(b) * wt
		}
	}

	bestIdx := -1
	bestWeight := 0.0
	for i := range buckets {
		if buckets[i].weight > bestWeight {
			bestWeight = buckets[i].weight
			bestIdx = i
		}
	}
	if bestIdx >= 0 && bestWeight > 0 {
		b := buckets[bestIdx]
		return clampByte(b.rSum / b.weight), clampByte(b.gSum / b.weight), clampByte(b.bSum / b.weight)
	}
	if fallbackCount > 0 {
		return clampByte(fallbackR / fallbackCount), clampByte(fallbackG / fallbackCount), clampByte(fallbackB / fallbackCount)
	}
	return 0x00, 0x7A, 0xFF
}

func rgbToHSL(r, g, b uint8) (h, s, l float64) {
	rf := float64(r) / 255.0
	gf := float64(g) / 255.0
	bf := float64(b) / 255.0
	maxV := math.Max(rf, math.Max(gf, bf))
	minV := math.Min(rf, math.Min(gf, bf))
	l = (maxV + minV) / 2.0
	if maxV == minV {
		return 0, 0, l
	}
	d := maxV - minV
	if l > 0.5 {
		s = d / (2.0 - maxV - minV)
	} else {
		s = d / (maxV + minV)
	}
	switch maxV {
	case rf:
		h = (gf - bf) / d
		if gf < bf {
			h += 6.0
		}
	case gf:
		h = (bf-rf)/d + 2.0
	default:
		h = (rf-gf)/d + 4.0
	}
	h /= 6.0
	return h, s, l
}

func hslToRGB(h, s, l float64) (uint8, uint8, uint8) {
	if s == 0 {
		v := clampByte(l * 255.0)
		return v, v, v
	}
	var q float64
	if l < 0.5 {
		q = l * (1.0 + s)
	} else {
		q = l + s - l*s
	}
	p := 2.0*l - q
	hue2rgb := func(t float64) float64 {
		for t < 0 {
			t += 1
		}
		for t > 1 {
			t -= 1
		}
		switch {
		case t < 1.0/6.0:
			return p + (q-p)*6.0*t
		case t < 1.0/2.0:
			return q
		case t < 2.0/3.0:
			return p + (q-p)*(2.0/3.0-t)*6.0
		default:
			return p
		}
	}
	return clampByte(hue2rgb(h+1.0/3.0) * 255.0), clampByte(hue2rgb(h) * 255.0), clampByte(hue2rgb(h-1.0/3.0) * 255.0)
}

func clampByte(v float64) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(math.Round(v))
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func formatRGBRaw(r, g, b uint8) string {
	return fmt.Sprintf("%02X%02X%02X", r, g, b)
}

func formatRGB(r, g, b uint8) string {
	return "#" + formatRGBRaw(r, g, b)
}
