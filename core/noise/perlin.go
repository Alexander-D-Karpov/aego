package noise

import "math"

func mix(x uint64) uint64 {
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}

func hash(seed uint64, x, y, z int64) uint64 {
	return mix(seed ^ (uint64(x)*0x9e3779b97f4a7c15 + uint64(y)*0xd1b54a32d192ed03 + uint64(z)*0x8cb92baa3f3d8dd7))
}

func lattice(p float64) (int64, float64) {
	f := math.Floor(p)
	return int64(f), p - f
}

func fade(t float64) float64 {
	if t > .5 {
		return 1 - fadeLow(1-t)
	}
	return fadeLow(t)
}

func fadeLow(t float64) float64 {
	a := float64(6*t) - 15
	b := float64(a*t) + 10
	return float64(float64(float64(t*t)*t) * b)
}

func lerp(a, b, t float64) float64 { return float64(float64(a*float64(1-t)) + float64(b*t)) }

func sign(x float64, h uint64) float64 {
	if h&1 != 0 {
		return -x
	}
	return x
}

func dot2(h uint64, x, y float64) float64 {
	switch h & 7 {
	case 0, 1, 2, 3:
		return sign(x, h) + sign(y, h>>1)
	case 4, 5:
		return sign(x, h)
	default:
		return sign(y, h)
	}
}

func dot3(h uint64, x, y, z float64) float64 {
	switch h % 3 {
	case 1:
		return sign(x, h>>8) + sign(z, h>>9)
	case 2:
		return sign(y, h>>8) + sign(z, h>>9)
	default:
		return sign(x, h>>8) + sign(y, h>>9)
	}
}

func perlin2(seed uint64, x, y float64) float64 {
	i, u := lattice(x)
	j, v := lattice(y)
	a, b := fade(u), fade(v)
	lo := lerp(dot2(hash(seed, i, j, 0), u, v), dot2(hash(seed, i+1, j, 0), u-1, v), a)
	hi := lerp(dot2(hash(seed, i, j+1, 0), u, v-1), dot2(hash(seed, i+1, j+1, 0), u-1, v-1), a)
	return .5 * lerp(lo, hi, b)
}

func perlin3(seed uint64, x, y, z float64) float64 {
	i, u := lattice(x)
	j, v := lattice(y)
	k, w := lattice(z)
	a, b, c := fade(u), fade(v), fade(w)
	plane := func(k int64, w float64) float64 {
		lo := lerp(dot3(hash(seed, i, j, k), u, v, w), dot3(hash(seed, i+1, j, k), u-1, v, w), a)
		hi := lerp(dot3(hash(seed, i, j+1, k), u, v-1, w), dot3(hash(seed, i+1, j+1, k), u-1, v-1, w), a)
		return lerp(lo, hi, b)
	}
	return .5 * lerp(plane(k, w), plane(k+1, w-1), c)
}
