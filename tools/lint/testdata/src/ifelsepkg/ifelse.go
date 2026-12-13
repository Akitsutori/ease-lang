package ifelsepkg

func cleanEarlyReturn(x int) int {
	if x < 0 {
		return -1
	}
	return x
}

func badElseAfterReturn(x int) int {
	if x < 0 {
		return -1
	} else { // want "unnecessary else after early exit"
		return x
	}
}

func badElseAfterContinue(xs []int) int {
	sum := 0
	for _, x := range xs {
		if x < 0 {
			continue
		} else { // want "unnecessary else after early exit"
			sum += x
		}
	}
	return sum
}

func badElseAfterBreak(xs []int) int {
	sum := 0
	for _, x := range xs {
		if x == 0 {
			break
		} else { // want "unnecessary else after early exit"
			sum += x
		}
	}
	return sum
}

func badElseAfterGoto(x int) int {
	if x == 0 {
		goto done
	} else { // want "unnecessary else after early exit"
		return x
	}
done:
	return 0
}

func allowedElseWithInitVar(m map[string]int) int {
	if v, ok := m["k"]; !ok {
		return 0
	} else {
		return v + 1
	}
}

func allowedElseIfChain(x int) int {
	if x == 0 {
		return 0
	} else if x == 1 {
		return 1
	}
	return 2
}
