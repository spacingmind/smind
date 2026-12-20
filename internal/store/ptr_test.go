package store

// ptr returns a pointer to v (test helper).
func ptr[T any](v T) *T { return &v }
