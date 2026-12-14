package app

import (
	s "github.com/egoist/mygo/style"
)

var (
	// Canvas & surface hierarchy aligned with mise GUI
	canvasBg      = s.LightDark(s.Hex("#f3f5f8"), s.Hex("#111318"))
	sidebarBg     = s.LightDark(s.Hex("#eceff4"), s.Hex("#161920"))
	cardBg        = s.LightDark(s.Hex("#ffffff"), s.Hex("#1c1f27"))
	cardSubtleBg  = s.LightDark(s.Hex("#f7f8fb"), s.Hex("#232732"))
	cardBorderCol = s.LightDark(s.RGBA(15, 23, 42, 0.07), s.RGBA(255, 255, 255, 0.08))
	hairlineCol   = s.LightDark(s.RGBA(15, 23, 42, 0.06), s.RGBA(255, 255, 255, 0.07))
	cardShadowCol = s.LightDark(s.RGBA(15, 23, 42, 0.05), s.RGBA(0, 0, 0, 0.0))

	// Adaptive semantic tint colors (aligned with mise GUI)
	successBg = s.LightDark(s.Hex("#dcfce7"), s.Hex("#14532d"))
	successFg = s.LightDark(s.Hex("#15803d"), s.Hex("#86efac"))
	warnBg    = s.LightDark(s.Hex("#fef3c7"), s.Hex("#451a03"))
	warnFg    = s.LightDark(s.Hex("#b45309"), s.Hex("#fcd34d"))
	dangerBg  = s.LightDark(s.Hex("#fee2e2"), s.Hex("#450a0a"))
	dangerFg  = s.LightDark(s.Hex("#b91c1c"), s.Hex("#fca5a5"))
	accentBg  = s.LightDark(s.Hex("#dbeafe"), s.Hex("#172554"))
	accentFg  = s.LightDark(s.Hex("#1d4ed8"), s.Hex("#93c5fd"))
	purpleBg  = s.LightDark(s.Hex("#ede9fe"), s.Hex("#2e1065"))
	purpleFg  = s.LightDark(s.Hex("#6d28d9"), s.Hex("#c4b5fd"))
	cyanBg    = s.LightDark(s.Hex("#cffafe"), s.Hex("#083344"))
	cyanFg    = s.LightDark(s.Hex("#0e7490"), s.Hex("#67e8f9"))

	// Solid icon tile colors for sidebar navigation
	navGreen  = s.Hex("#16a34a")
	navBlue   = s.Hex("#2563eb")
	navPurple = s.Hex("#7c3aed")
	navCyan   = s.Hex("#0891b2")
	navAmber  = s.Hex("#d97706")
	navIndigo = s.Hex("#4f46e5")
	navSlate  = s.Hex("#475569")

	// Layout containers
	rootRow = s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Background(canvasBg),
	)

	sidebarCol = s.Of(
		s.Width(220),
		s.Height(s.Fill),
		s.Background(sidebarBg),
		s.BorderWidth(0, 1, 0, 0),
		s.BorderColor(hairlineCol),
	)

	mainCol = s.Of(
		s.Grow(1),
		s.Height(s.Fill),
		s.MinWidth(0),
		s.Background(canvasBg),
	)

	topBar = s.Of(
		s.Width(s.Fill),
		s.Padding(16, 24, 12, 24),
		s.Gap(10),
		s.Background(canvasBg),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(hairlineCol),
	)

	statusBar = s.Of(
		s.Width(s.Fill),
		s.Height(30),
		s.Padding(0, 20),
		s.Align(s.Center),
		s.Justify(s.SpaceBetween),
		s.Gap(12),
		s.BorderWidth(1, 0, 0, 0),
		s.BorderColor(hairlineCol),
		s.Background(sidebarBg),
	)

	// Floating elevated cards
	cardStyle = s.Of(
		s.Width(s.Fill),
		s.Padding(18, 20),
		s.Gap(12),
		s.Radius(14),
		s.Background(cardBg),
		s.BorderWidth(1),
		s.BorderColor(cardBorderCol),
		s.Shadow(s.BoxShadow{Y: 1, Blur: 6, Color: cardShadowCol}),
	)

	subRowStyle = s.Of(
		s.Width(s.Fill),
		s.Padding(10, 12),
		s.Radius(10),
		s.Align(s.Center),
		s.Justify(s.SpaceBetween),
		s.Gap(10),
		s.Background(cardSubtleBg),
	)

	// Sidebar nav item styles
	navRowStyle = s.Of(
		s.Width(s.Fill),
		s.Padding(7, 10),
		s.Radius(8),
		s.Align(s.Center),
		s.Justify(s.SpaceBetween),
		s.Gap(8),
		s.Cursor(s.CursorPointer),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
	)

	navRowSelected = s.Of(
		s.Background(s.Palette.Accent),
		s.Hover(s.Background(s.Palette.Accent)),
		s.TextColor(s.Palette.AccentText),
	)

	// Typography hierarchy
	titleText = s.Of(
		s.FontSize(20),
		s.FontWeight(s.Bold),
		s.TextColor(s.Palette.Text),
	)

	kpiNumber = s.Of(
		s.FontSize(28),
		s.FontWeight(s.Bold),
		s.TextColor(s.Palette.Text),
	)

	cardTitle = s.Of(
		s.FontSize(15),
		s.FontWeight(s.Semibold),
		s.TextColor(s.Palette.Text),
	)

	sectionHeading = s.Of(
		s.FontSize(11),
		s.FontWeight(s.Semibold),
		s.TextColor(s.Palette.TextMuted),
	)

	mutedText = s.Of(
		s.FontSize(12),
		s.TextColor(s.Palette.TextMuted),
	)

	monoText = s.Of(
		s.Font("Menlo, SF Mono, ui-monospace, monospace"),
		s.FontSize(12),
	)

	// Pills / tags
	pillBase = s.Of(
		s.Padding(2, 9),
		s.Radius(999),
		s.FontSize(11),
		s.FontWeight(s.Medium),
	)

	pillSuccess = s.Of(pillBase, s.Background(successBg), s.TextColor(successFg))
	pillWarn    = s.Of(pillBase, s.Background(warnBg), s.TextColor(warnFg))
	pillDanger  = s.Of(pillBase, s.Background(dangerBg), s.TextColor(dangerFg))
	pillAccent  = s.Of(pillBase, s.Background(accentBg), s.TextColor(accentFg))
	pillPurple  = s.Of(pillBase, s.Background(purpleBg), s.TextColor(purpleFg))
	pillCyan    = s.Of(pillBase, s.Background(cyanBg), s.TextColor(cyanFg))
	pillMuted   = s.Of(pillBase, s.Background(cardSubtleBg), s.TextColor(s.Palette.TextMuted))

	compactBtn = s.Of(
		s.Padding(5, 11),
		s.Radius(8),
		s.FontSize(12),
	)
)
