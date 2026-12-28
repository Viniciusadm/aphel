package site

import (
	"math"

	"golang.org/x/image/draw"
)

const lanczosLobes = 3

var lanczos = &draw.Kernel{Support: lanczosLobes, At: func(distance float64) float64 {
	if distance == 0 {
		return 1
	}
	angle := math.Pi * distance
	return lanczosLobes * math.Sin(angle) * math.Sin(angle/lanczosLobes) / (angle * angle)
}}
