package thermal

import (
	"math"

	"c-thermal-studio/internal/protocol"
)

type Region struct {
	X0, Y0, X1, Y1 int
}

type Stats struct {
	Min, Max, Mean, Center float32
	Valid                  int
	Total                  int
}

// RegionStats 统计区域内温度，忽略 NaN 与 Inf。
func RegionStats(frame *protocol.ThermalFrame, r Region) Stats {
	nan := float32(math.NaN())
	stats := Stats{Min: nan, Max: nan, Mean: nan, Center: nan}
	if frame == nil {
		return stats
	}
	x0, y0, x1, y1 := clipRegion(r)
	if x0 > x1 || y0 > y1 {
		return stats
	}
	stats.Total = (x1 - x0 + 1) * (y1 - y0 + 1)

	min, max := float32(math.Inf(1)), float32(math.Inf(-1))
	sum := float32(0)
	for y := y0; y <= y1; y++ {
		row := y * protocol.ThermalCols
		for x := x0; x <= x1; x++ {
			temp := frame.Temps[row+x]
			if !validTemp(temp) {
				continue
			}
			if temp < min {
				min = temp
			}
			if temp > max {
				max = temp
			}
			sum += temp
			stats.Valid++
		}
	}
	if stats.Valid > 0 {
		stats.Min = min
		stats.Max = max
		stats.Mean = sum / float32(stats.Valid)
	}

	cx, cy := (x0+x1)/2, (y0+y1)/2
	center := frame.Temps[cy*protocol.ThermalCols+cx]
	if !validTemp(center) {
		center = nearestValid(frame, cx, cy)
	}
	stats.Center = center
	return stats
}

// LineProfile 以 Bresenham 算法采样两点间的温度，越界采样为 NaN。
func LineProfile(frame *protocol.ThermalFrame, x0, y0, x1, y1 int) []float32 {
	if frame == nil {
		return nil
	}
	dx := absInt(x1 - x0)
	dy := absInt(y1 - y0)
	length := dx
	if dy > length {
		length = dy
	}
	profile := make([]float32, 0, length+1)

	sx, sy := 1, 1
	if x0 > x1 {
		sx = -1
	}
	if y0 > y1 {
		sy = -1
	}
	dy = -dy
	err := dx + dy
	x, y := x0, y0
	for {
		profile = append(profile, frameTemp(frame, x, y))
		if x == x1 && y == y1 {
			break
		}
		e2 := 2 * err
		if e2 >= dy {
			err += dy
			x += sx
		}
		if e2 <= dx {
			err += dx
			y += sy
		}
	}
	return profile
}

func frameTemp(frame *protocol.ThermalFrame, x, y int) float32 {
	if x < 0 || x >= protocol.ThermalCols || y < 0 || y >= protocol.ThermalRows {
		return float32(math.NaN())
	}
	return frame.Temps[y*protocol.ThermalCols+x]
}

func clipRegion(r Region) (x0, y0, x1, y1 int) {
	x0, x1 = r.X0, r.X1
	if x0 > x1 {
		x0, x1 = x1, x0
	}
	y0, y1 = r.Y0, r.Y1
	if y0 > y1 {
		y0, y1 = y1, y0
	}
	if x0 < 0 {
		x0 = 0
	}
	if y0 < 0 {
		y0 = 0
	}
	if x1 >= protocol.ThermalCols {
		x1 = protocol.ThermalCols - 1
	}
	if y1 >= protocol.ThermalRows {
		y1 = protocol.ThermalRows - 1
	}
	return x0, y0, x1, y1
}

func nearestValid(frame *protocol.ThermalFrame, x, y int) float32 {
	bestDist := math.MaxInt
	best := float32(math.NaN())
	for row := 0; row < protocol.ThermalRows; row++ {
		dy := row - y
		for col := 0; col < protocol.ThermalCols; col++ {
			temp := frame.Temps[row*protocol.ThermalCols+col]
			if !validTemp(temp) {
				continue
			}
			dx := col - x
			dist := dx*dx + dy*dy
			if dist < bestDist {
				bestDist = dist
				best = temp
			}
		}
	}
	return best
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
