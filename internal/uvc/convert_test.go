//go:build windows

package uvc

import "testing"

func TestYUVToRGBFullRange(t *testing.T) {
	cases := []struct {
		name    string
		y, u, v int
		r, g, b uint8
	}{
		{"black", 0, 128, 128, 0, 0, 0},
		{"white", 255, 128, 128, 255, 255, 255},
		{"red", 76, 85, 255, 255, 0, 0},
		{"green", 150, 44, 21, 0, 255, 0},
		{"blue", 29, 255, 107, 0, 0, 255},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, g, b := yuvToRGB(tc.y, tc.u, tc.v)
			if diff(r, tc.r) > 2 || diff(g, tc.g) > 2 || diff(b, tc.b) > 2 {
				t.Fatalf("yuv(%d,%d,%d) = (%d,%d,%d)，期望 (%d,%d,%d)",
					tc.y, tc.u, tc.v, r, g, b, tc.r, tc.g, tc.b)
			}
		})
	}
}

func diff(a, b uint8) int {
	if a > b {
		return int(a - b)
	}
	return int(b - a)
}
