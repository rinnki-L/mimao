package core

import "github.com/egoist/mygo/ui"

// Radii mirror the "便当盒网格 / Bento Box Grid" recipe: cards round at 24
// (the guide's 16-24px range), surfaces at RadiusLG, controls a touch tighter.
const (
	RadiusSM   = 10
	RadiusMD   = 14
	RadiusLG   = 24
	RadiusXL   = 28
	RadiusPill = 999
)

// SeedColor is one entry of the nine-state theme palette (8 seeds + system accent).
type SeedColor struct {
	Key   string
	Label string
	Color ui.Color
}

// SeedColors mirrors lib/shell/app.dart's seedColors.
var SeedColors = []SeedColor{
	{"violet", "紫罗兰", ui.RGB(0x7C, 0x6B, 0xFF)},
	{"green", "青绿", ui.RGB(0x3E, 0x8E, 0x6E)},
	{"ochre", "赭黄", ui.RGB(0xB4, 0x78, 0x2E)},
	{"blue", "天蓝", ui.RGB(0x3D, 0x6F, 0xE0)},
	{"rose", "玫红", ui.RGB(0xD0, 0x54, 0x74)},
	{"teal", "青碧", ui.RGB(0x00, 0x89, 0x7B)},
	{"orange", "橘橙", ui.RGB(0xE0, 0x6C, 0x00)},
	{"slate", "石板灰", ui.RGB(0x54, 0x6E, 0x7A)},
}

// AccentFor returns the seed color for key, defaulting to violet.
func AccentFor(key string) ui.Color {
	for _, s := range SeedColors {
		if s.Key == key {
			return s.Color
		}
	}
	return SeedColors[0].Color
}
