package schooldistrictrfp

import (
	"fmt"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"time"
)

// Params are query parameters for a list endpoint.
//
// Values are encoded like this:
//   - nil and nil pointers are dropped,
//   - bool becomes true or false,
//   - slices and arrays are joined with commas (comma means OR),
//   - time.Time becomes YYYY-MM-DD,
//   - numbers are written without exponent,
//   - pointers are dereferenced, fmt.Stringer values use String().
//
// The API rejects unknown parameter names with 400 unknown_parameter, so a
// typo surfaces as an error matching ErrInvalidRequest.
type Params map[string]any

// Values encodes p into url.Values.
func (p Params) Values() (url.Values, error) {
	q := url.Values{}
	for k, v := range p {
		s, ok, err := encodeValue(v)
		if err != nil {
			return nil, &Error{Code: "invalid_parameter", Param: k, Message: err.Error(), kind: ErrInvalidRequest}
		}
		if ok {
			q.Set(k, s)
		}
	}
	return q, nil
}

// with returns a copy of p with extra keys set.
func (p Params) with(kv ...any) Params {
	out := make(Params, len(p)+len(kv)/2)
	for k, v := range p {
		out[k] = v
	}
	for i := 0; i+1 < len(kv); i += 2 {
		out[kv[i].(string)] = kv[i+1]
	}
	return out
}

func encodeValue(v any) (string, bool, error) {
	switch x := v.(type) {
	case nil:
		return "", false, nil
	case string:
		return x, true, nil
	case bool:
		return strconv.FormatBool(x), true, nil
	case time.Time:
		return x.Format("2006-01-02"), true, nil
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), true, nil
	case float32:
		return strconv.FormatFloat(float64(x), 'f', -1, 32), true, nil
	case []string:
		return strings.Join(x, ","), true, nil
	case fmt.Stringer:
		rv := reflect.ValueOf(v)
		if rv.Kind() == reflect.Ptr && rv.IsNil() {
			return "", false, nil
		}
		return x.String(), true, nil
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Ptr, reflect.Interface:
		if rv.IsNil() {
			return "", false, nil
		}
		return encodeValue(rv.Elem().Interface())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.FormatInt(rv.Int(), 10), true, nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return strconv.FormatUint(rv.Uint(), 10), true, nil
	case reflect.String:
		return rv.String(), true, nil
	case reflect.Bool:
		return strconv.FormatBool(rv.Bool()), true, nil
	case reflect.Slice, reflect.Array:
		if rv.Kind() == reflect.Slice && rv.IsNil() {
			return "", false, nil
		}
		parts := make([]string, 0, rv.Len())
		for i := 0; i < rv.Len(); i++ {
			s, ok, err := encodeValue(rv.Index(i).Interface())
			if err != nil {
				return "", false, err
			}
			if ok {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, ","), true, nil
	}
	return "", false, fmt.Errorf("unsupported value type %T", v)
}

// escapeID escapes one path segment (a leaid, contract, certificate,
// supplier or meeting ID).
func escapeID(id string) (string, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return "", &Error{Code: "missing_parameter", Message: "an ID is required", kind: ErrInvalidRequest}
	}
	return url.PathEscape(id), nil
}
