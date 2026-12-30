package telephony

import (
	"strings"
	"testing"
	"time"

	"aphel/fault"
	"aphel/files"
)

func TestCallDetailsAreTidied(t *testing.T) {
	var problems fault.Problems
	blank, long, address := "  ", strings.Repeat("9", longestPhone+1), " https://x/1.mp3 "
	if tidied(&blank, phoneField, longestPhone, &problems) != nil || len(problems) > 0 {
		t.Error("a blank text is absent")
	}
	if tidied(&long, phoneField, longestPhone, &problems) != nil || !problems.On(phoneField) {
		t.Error("a long text is refused")
	}
	if found := tidyRecording(&address, &problems); found == nil || *found != "https://x/1.mp3" {
		t.Error("the address is trimmed")
	}
	unsafe := "ftp://x"
	if tidyRecording(&unsafe, &problems) != nil || !problems.On(recordingField) {
		t.Error("only http addresses are recordings")
	}
	seconds := int64(longestCall + 1)
	if tidyDuration(&seconds, &problems) != nil || !problems.On("duration_seconds") {
		t.Error("a call lasts at most one day")
	}
}

func TestPluginsReportTheirOwnCalls(t *testing.T) {
	for provider, owned := range map[string]bool{"voip": true, "voip.sip": true, "voipx": false, "other": false} {
		if ownedBy("voip", provider) != owned {
			t.Error(provider)
		}
	}
	if ownedBy("", "") {
		t.Error("a person owns no provider")
	}
}

func TestEventsOnlyChangeWhatTheyTell(t *testing.T) {
	seconds := int64(5)
	found := (&eventRequest{Duration: &seconds}).changes()
	if !found.Duration.Set || found.Phone.Set || found.RecordingURL.Set || found.OutcomeKey != nil {
		t.Errorf("%+v", found)
	}
}

func TestReportPeriod(t *testing.T) {
	zone, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		t.Fatal(err)
	}
	from, to, mine := "2026-01-01", "2026-01-31", " me "
	found, err := (&reportQuery{From: &from, To: &to, OwnerID: &mine}).resolve("ana", zone)
	if err != nil || *found.OwnerID != "ana" || found.From.Hour() != 3 || found.To.Day() != 1 || found.To.Month() != time.February {
		t.Fatalf("%+v %v", found, err)
	}
	usual, err := (&reportQuery{}).resolve("ana", zone)
	if err != nil || usual.To.Sub(usual.From) != usualDays*day {
		t.Errorf("%+v %v", usual, err)
	}
	for _, wrong := range [][2]string{{"2026-02-01", "2026-01-01"}, {"2024-01-01", "2026-01-01"}, {"x", "2026-01-01"}} {
		if _, err := (&reportQuery{From: &wrong[0], To: &wrong[1]}).resolve("ana", zone); err == nil {
			t.Error(wrong)
		}
	}
}

func TestReportRanksThoseWhoCalledMost(t *testing.T) {
	made := &tally{users: map[string]*userReport{}, outcomes: map[[2]string]*outcomeCount{}, keys: map[string]bool{"answered": true}}
	ana, bia := &files.User{ID: "a"}, &files.User{ID: "b"}
	made.add(ana, &reportedCall{"1", "missed", 0})
	made.add(bia, &reportedCall{"2", "missed", 0})
	made.add(bia, &reportedCall{"3", "answered", 60})
	made.add(bia, &reportedCall{"4", "answered", 30})
	ranked := made.ranked()
	if len(ranked) != 2 || ranked[0].User != bia || ranked[0].Connected != 2 || ranked[0].Seconds != 90 {
		t.Fatalf("%+v", ranked)
	}
	if counted := ranked[0].Outcomes; len(counted) != 2 || counted[0] != (outcomeCount{"answered", 2}) {
		t.Errorf("%+v", counted)
	}
}

func TestOutcomeKeysAreFree(t *testing.T) {
	known := []outcome{{Key: "missed"}, {Key: "missed_2"}}
	if found := freeKey("missed", known); found != "missed_3" {
		t.Error(found)
	}
}
