package coglimitspkg

func flatSwitchClean(x int) int {
	switch x {
	case 1:
		return 1
	case 2:
		return 2
	case 3:
		return 3
	case 4:
		return 4
	case 5:
		return 5
	case 6:
		return 6
	case 7:
		return 7
	case 8:
		return 8
	case 9:
		return 9
	case 10:
		return 10
	default:
		return 0
	}
}

func tooDeeplyNested(a, b, c, d, e, f bool) int { // want "coglimitspkg/coglimits.go:tooDeeplyNested exceeds complexity limits"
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

func tooHighCognitive(a bool) int { // want "coglimitspkg/coglimits.go:tooHighCognitive exceeds complexity limits"
	s := 0
	for i := 0; i < 20; i++ {
		if a && i%2 == 0 {
			if i%3 == 0 {
				if i%5 == 0 {
					s++
				}
			}
			if i%7 == 0 {
				s += 2
			}
		} else {
			if i%4 == 0 {
				s--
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
	}
	return s
}
