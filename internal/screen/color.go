package screen

import (
	"math"
	"strconv"
)

// RGB is a color in sRGB.
type RGB struct{ R, G, B uint8 }

func Hex(s string) RGB {
	if len(s) == 7 && s[0] == '#' {
		v, err := strconv.ParseUint(s[1:], 16, 32)
		if err == nil {
			return RGB{uint8(v >> 16), uint8(v >> 8), uint8(v)}
		}
	}
	return RGB{}
}

// mix blends toward o by t, from 0 (c) to 1 (o). It blends in OKLab, so the
// colors between two hues stay as bright as the ends.
func (c RGB) Mix(o RGB, t float64) RGB {
	t = max(0, min(1, t))
	if t == 0 {
		return c
	}
	if t == 1 {
		return o
	}
	l1, a1, b1 := c.Lab()
	l2, a2, b2 := o.Lab()
	return fromLab(l1+(l2-l1)*t, a1+(a2-a1)*t, b1+(b2-b1)*t)
}

func linear(v uint8) float64 {
	x := float64(v) / 255
	if x <= 0.04045 {
		return x / 12.92
	}
	return math.Pow((x+0.055)/1.055, 2.4)
}

func gamma(x float64) uint8 {
	if x <= 0.0031308 {
		x *= 12.92
	} else {
		x = 1.055*math.Pow(x, 1/2.4) - 0.055
	}
	return uint8(max(0, min(255, math.Round(x*255))))
}

func (c RGB) Lab() (float64, float64, float64) {
	r, g, b := linear(c.R), linear(c.G), linear(c.B)
	l := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*b)
	m := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*b)
	s := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*b)
	return 0.2104542553*l + 0.7936177850*m - 0.0040720468*s,
		1.9779984951*l - 2.4285922050*m + 0.4505937099*s,
		0.0259040371*l + 0.7827717662*m - 0.8086757660*s
}

func fromLab(L, a, b float64) RGB {
	r, g, bl := labLinear(L, a, b)
	return RGB{gamma(r), gamma(g), gamma(bl)}
}

// labLinear turns OKLab into linear sRGB, which is outside 0 to 1 for a
// color the screen can't show.
func labLinear(L, a, b float64) (float64, float64, float64) {
	l := math.Pow(L+0.3963377774*a+0.2158037573*b, 3)
	m := math.Pow(L-0.1055613458*a-0.0638541728*b, 3)
	s := math.Pow(L-0.0894841775*a-1.2914855480*b, 3)
	return 4.0767416621*l - 3.3077115913*m + 0.2309699292*s,
		-1.2684380046*l + 2.6097574011*m - 0.3413193965*s,
		-0.0041960863*l - 0.7034186147*m + 1.7076147010*s
}

// lch is a color from OKLCH: lightness from 0 to 1, chroma, and hue in
// degrees. It lowers the chroma until the screen can show the color, so the
// hue and the lightness stay.
func LCH(l, c, h float64) RGB {
	a, b := math.Cos(h*math.Pi/180), math.Sin(h*math.Pi/180)
	for ; c > 0; c -= 0.005 {
		r, g, bl := labLinear(l, c*a, c*b)
		if min(r, g, bl) >= -0.001 && max(r, g, bl) <= 1.001 {
			return fromLab(l, c*a, c*b)
		}
	}
	return fromLab(l, 0, 0)
}

// along is the color at f, from 0 to 1, on a gradient through stops.
func Along(stops []RGB, f float64) RGB {
	f = max(0, min(1, f)) * float64(len(stops)-1)
	i := min(int(f), len(stops)-2)
	return stops[i].Mix(stops[i+1], f-float64(i))
}
