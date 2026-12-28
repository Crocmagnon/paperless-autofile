package filing

import (
	"strconv"
	"strings"
	"time"
)

// French and English names and usual abbreviations, without accents: OCR often loses them.
var months = func() map[string]time.Month {
	m := map[string]time.Month{}
	for i, names := range [12]string{
		"janvier january janv jan",
		"fevrier february fevr fev feb",
		"mars march mar",
		"avril april avr apr",
		"mai may",
		"juin june jun",
		"juillet july juil juill jul",
		"aout august aug",
		"septembre september sept sep",
		"octobre october oct",
		"novembre november nov",
		"decembre december dec",
	} {
		for _, n := range strings.Fields(names) {
			m[n] = time.Month(i + 1)
		}
	}
	return m
}()

var unaccent = strings.NewReplacer("é", "e", "û", "u")

func parseMonth(s string) (time.Month, bool) {
	if n, err := strconv.Atoi(s); err == nil {
		return time.Month(n), len(s) <= 2 && n >= 1 && n <= 12
	}
	m, ok := months[strings.TrimSuffix(unaccent.Replace(strings.ToLower(s)), ".")]
	return m, ok
}
