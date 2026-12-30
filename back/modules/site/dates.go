package site

import (
	"fmt"
	"strings"
	"time"
)

const usualDate = "%d/%m/%Y"

var (
	momentLayouts = []string{"2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02"}
	dateLayouts   = map[byte]string{
		'Y': "2006", 'm': "01", 'd': "02", 'e': "_2", 'H': "15", 'I': "03", 'M': "04", 'S': "05", 'p': "PM", 'P': "pm", 'y': "06",
		'B': "January", 'b': "Jan", 'h': "Jan", 'A': "Monday", 'a': "Mon", 'j': "002", 'F': "2006-01-02", 'T': "15:04:05", 'X': "15:04:05",
		'R': "15:04", 'D': "01/02/06", 'x': "01/02/06", 'c': "Mon Jan _2 15:04:05 2006", 'r': "03:04:05 PM", 'v': "_2-Jan-2006",
	}
)

func readMoment(written string) (time.Time, bool) {
	if moment, err := time.Parse(time.RFC3339Nano, written); err == nil {
		return moment.UTC(), true
	}
	for _, layout := range momentLayouts {
		if moment, err := time.Parse(layout, written); err == nil {
			return moment, true
		}
	}
	return time.Time{}, false
}

func datePart(moment time.Time, letter byte, padded bool) (string, bool) {
	if layout, known := dateLayouts[letter]; known {
		part := moment.Format(layout)
		if !padded {
			if part = strings.TrimLeft(part, "0 "); part == "" {
				part = "0"
			}
		}
		return part, true
	}
	_, week := moment.ISOWeek()
	switch letter {
	case '%':
		return "%", true
	case 'n':
		return "\n", true
	case 't':
		return "\t", true
	case 'k':
		return fmt.Sprintf("%2d", moment.Hour()), true
	case 'l':
		return fmt.Sprintf("%2d", (moment.Hour()+11)%12+1), true
	case 'u':
		return fmt.Sprint((int(moment.Weekday())+6)%7 + 1), true
	case 'w':
		return fmt.Sprint(int(moment.Weekday())), true
	case 'V':
		return fmt.Sprintf("%02d", week), true
	case 'C':
		return fmt.Sprintf("%02d", moment.Year()/100), true
	case 's':
		return fmt.Sprint(moment.Unix()), true
	}
	return "", false
}

func formatDate(written, layout string) string {
	if written == "" {
		return ""
	}
	moment, valid := readMoment(written)
	if !valid {
		return written
	}
	var shown strings.Builder
	for index := 0; index < len(layout); index++ {
		if layout[index] != '%' {
			shown.WriteByte(layout[index])
			continue
		}
		index++
		padded := true
		if index < len(layout) && layout[index] == '-' {
			padded = false
			index++
		}
		if index >= len(layout) {
			return written
		}
		part, known := datePart(moment, layout[index], padded)
		if !known {
			return written
		}
		shown.WriteString(part)
	}
	return shown.String()
}
