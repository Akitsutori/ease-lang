package cogbasepkg // want "stale easecog baseline entry \"cogbasepkg/cogbase.go:removedFunc\""

func pinnedOK(a, b, c, d, e, f bool) int {
	if a {
		if b {
			if c {
				if d {
					if e {
						if f {
							return 1
						}
					}
				}
			}
		}
	}
	return 0
}

func pinnedExceeded(a, b, c, d, e, f, g bool) int { // want "cogbasepkg/cogbase.go:pinnedExceeded exceeded its baseline"
	if a {
		if b {
			if c {
				if d {
					if e {
						if f {
							if g {
								return 1
							}
						}
					}
				}
			}
		}
	}
	return 0
}

func pinnedNowFits(a bool) int { // want "cogbasepkg/cogbase.go:pinnedNowFits now fits within limits"
	if a {
		return 1
	}
	return 0
}

func pinnedImprovedCog(a bool) int { // want "cogbasepkg/cogbase.go:pinnedImprovedCog improved below baseline"
	s := 0
	for i := 0; i < 25; i++ {
		if a && i%2 == 0 {
			if i%3 == 0 {
				if i%5 == 0 {
					s++
				}
			}
			if i%7 == 0 {
				s += 2
			}
		}
		if i > 10 || !a {
			s++
		}
		if i == 15 {
			s += 3
		}
		if i == 16 {
			s += 4
		}
		if i == 17 {
			s += 5
		}
		if i == 18 {
			s += 6
		}
		if i == 19 {
			s += 7
		}
		if i == 20 {
			s += 8
		}
		if i == 21 {
			s += 9
		}
		if i == 22 {
			s += 10
		}
		if i == 23 {
			s += 11
		}
		if i == 24 {
			s += 12
		}
		if i == 25 {
			s += 13
		}
		if i == 26 {
			s += 14
		}
		if i == 27 {
			s += 15
		}
		if i == 28 {
			s += 16
		}
		if i == 29 {
			s += 17
		}
		if i == 30 {
			s += 18
		}
		if i == 31 {
			s += 19
		}
		if i == 32 {
			s += 20
		}
		if i == 33 {
			s += 21
		}
	}
	return s
}
