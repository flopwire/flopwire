package format

import "strconv"

// Thousands is n, a round number of thousands as 20k.
func Thousands(n int) string {
	if n >= 1000 && n%1000 == 0 {
		return strconv.Itoa(n/1000) + "k"
	}
	return strconv.Itoa(n)
}
