package tui

// The two side panels of the diff view (History, a file's Timeline) move
// their selection over their rows the same way: a row is named by its key
// across reloads, j and k step to the next or the previous selectable
// row's key, and the ends hold. The panels differ in their rows and keys,
// so the walk lives here once, generic over the row type.

// nextKey is the key of the selectable row step positions from cur among
// rows: the selectable rows in order, cur's place among them, clamped to
// the ends. "" when no row is selectable (the views' selectable rows
// never key ""). When cur is not among them, the first one's key: a
// selection no row holds any more lands on the first row.
func nextKey[R any](rows []R, key func(R) string, selectable func(R) bool, cur string, step int) string {
	var keys []string
	at := -1
	for _, r := range rows {
		if !selectable(r) {
			continue
		}
		if key(r) == cur {
			at = len(keys)
		}
		keys = append(keys, key(r))
	}
	if len(keys) == 0 {
		return ""
	}
	next := clamp(at+step, 0, len(keys)-1)
	if at < 0 {
		next = 0
	}
	return keys[next]
}
