package httpx

import (
	"net/http"
	"strconv"

	"github.com/nitin1chandani/payments/internal/platform/apperr"
)

// HandleFunc is an HTTP Handler that returns its error instead of writing it.
// The error goes to the client through Error, like every other error.
// Only return one before writing to w.
type HandlerFunc func(w http.ResponseWriter, r *http.Request) error

func (f HandlerFunc) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if err := f(w, r); err != nil {
		Error(w, r, err)
	}
}

func QueryInt(r *http.Request, key string, def int) (int, error) {
	valueString := r.URL.Query().Get(key)
	if valueString == "" {
		return def, nil
	}

	valueNumber, err := strconv.Atoi(valueString)
	if err != nil {
		var v apperr.ValidationError
		v.Add(key, "must be a whole number")
		return 0, v.Err()
	}
	return valueNumber, nil
}
