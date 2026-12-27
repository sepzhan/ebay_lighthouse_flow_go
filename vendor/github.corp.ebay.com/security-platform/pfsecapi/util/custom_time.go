package util

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

type CustomTime time.Time

var timeLayouts = []string{time.RFC3339, "2006-01-02T15:04:05.000-0700"}

// UnmarshalJSON Parses the json string in the custom format
func (ct *CustomTime) UnmarshalJSON(b []byte) (err error) {
	s := strings.Trim(string(b), `"`)
	for _, layout := range timeLayouts {
		if nt, err1 := time.Parse(layout, s); err1 == nil {
			*ct = CustomTime(nt)
			return nil
		} else if err == nil {
			err = err1 // save the first error
		}
	}
	return err
}

// MarshalJSON writes a quoted string in the custom format
func (ct CustomTime) MarshalJSON() ([]byte, error) {
	return json.Marshal(ct.String())
}

// String returns the time in the custom format
func (ct *CustomTime) String() string {
	t := time.Time(*ct)
	return fmt.Sprintf("%v", t.Format(timeLayouts[0]))
}
