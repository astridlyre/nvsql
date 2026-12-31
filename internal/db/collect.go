package db

import "errors"

var errEnough = errors.New("enough rows")

// Collect keeps the rows of a stream, up to the limit. Adapters can build Run
// on it.
func Collect(limit Limit, stream func(Sink) error) (Result, error) {
	result, size := Result{Affected: Unknown}, 0
	err := stream(Sink{
		Columns: func(names []string) error { result.Columns = names; return nil },
		Row: func(values []Value) error {
			if len(result.Rows) >= limit.Rows || size >= limit.Bytes {
				result.Truncated = true
				return errEnough
			}
			for _, value := range values {
				size += len(value.Text)
			}
			result.Rows = append(result.Rows, values)
			return nil
		},
		Another: func() { result.Others++ },
	})
	if err != nil && !errors.Is(err, errEnough) {
		return Result{}, err
	}
	return result, nil
}
