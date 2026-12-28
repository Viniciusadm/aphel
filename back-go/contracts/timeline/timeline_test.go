package timeline

import (
	"testing"
	"time"
)

func TestCursorsSurviveTheRoundTrip(t *testing.T) {
	cursor := Cursor{time.UnixMicro(1_700_000_000_123_456).UTC(), "note:ab-1"}
	read := DecodeCursor(cursor.Encode())
	if read == nil || *read != cursor {
		t.Errorf("%+v", read)
	}
	for _, written := range []string{"", "0", "zz", Cursor{cursor.At, "a b"}.Encode(), Cursor{cursor.At, ""}.Encode()} {
		if found := DecodeCursor(written); found != nil {
			t.Errorf("%q was read as %+v", written, found)
		}
	}
}
