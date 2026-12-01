package sqldb

import (
	"database/sql/driver"
	"fmt"
	"regexp"
	"sync"

	"modernc.org/sqlite"
)

// compiled keeps each regular expression the regexp function has
// compiled. Callers match against a few fixed expressions, such as the
// stack patterns of the config's grants, so it stays small.
var compiled sync.Map

func init() {
	// SQLite reads x REGEXP y as regexp(y, x) and ships no such function.
	sqlite.MustRegisterDeterministicScalarFunction("regexp", 2, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		pattern, ok1 := text(args[0])
		s, ok2 := text(args[1])
		if !ok1 || !ok2 {
			return nil, nil
		}
		re, ok := compiled.Load(pattern)
		if !ok {
			c, err := regexp.Compile(pattern)
			if err != nil {
				return nil, fmt.Errorf("regexp: %v", err)
			}
			re, _ = compiled.LoadOrStore(pattern, c)
		}
		return re.(*regexp.Regexp).MatchString(s), nil
	})
}

// text is a SQL value as a string, false for NULL or a value that is not
// text.
func text(v driver.Value) (string, bool) {
	switch v := v.(type) {
	case string:
		return v, true
	case []byte:
		return string(v), true
	}
	return "", false
}
