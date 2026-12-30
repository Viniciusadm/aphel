package connectors

import (
	"testing"
	"time"

	"aphel/contracts/connectors"
	"aphel/fault"
	"aphel/record"
)

func pointer(written string) *string { return &written }

func resolved(t *testing.T, watched *folder, original string, outcome *connectors.Outcome, owner record.Values) (string, error) {
	t.Helper()
	made := watched.destination(t.Context(), original, outcome, time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC))
	made.owner = func() record.Values { return owner }
	return made.resolve()
}

func TestDestinationOfReceivedFiles(t *testing.T) {
	owner := record.Values{"tax_id": "12.345.678/0001-90", "custom_fields": map[string]any{"unit": map[string]any{"label": "Matriz"}}}
	watched := &folder{Path: `D:\Entrada`, Root: pointer(`D:\Clientes\`), Accepted: pointer(`{owner.tax_id|digits}\{owner.unit|upper}\{name}`), Unaccepted: pointer(`Outros/{year}-{month}/{original}`)}
	accepted := &connectors.Outcome{Status: connectors.Accepted, Filing: &connectors.Filing{Name: pointer("CND: março/2026"), Date: pointer("2026-11-05T10:00:00Z")}}
	for _, one := range []struct {
		outcome        *connectors.Outcome
		owner          record.Values
		target, refuse string
	}{
		{accepted, owner, `D:\Clientes\12345678000190\MATRIZ\CND- março-2026.PDF`, ""},
		{accepted, nil, "", "{owner.tax_id} has no value for this file"},
		{&connectors.Outcome{Status: connectors.Pending}, nil, `D:\Clientes\Outros\2026-03\guia.PDF`, ""},
	} {
		target, err := resolved(t, watched, "guia.PDF", one.outcome, one.owner)
		if target != one.target || err == nil && one.refuse != "" || err != nil && err.Error() != one.refuse {
			t.Errorf("%q %v", target, err)
		}
	}
	watched.Accepted = nil
	if target, err := resolved(t, watched, "guia.PDF", accepted, owner); target != "" || err != nil {
		t.Errorf("without template: %q %v", target, err)
	}
	inside := &folder{Path: "/dados", Subfolders: true, Root: pointer("/"), Accepted: pointer("dados/{name}")}
	if _, err := resolved(t, inside, "a.txt", &connectors.Outcome{Status: connectors.Accepted}, nil); err == nil || err.Error() != "the destination is inside the watched folder" {
		t.Errorf("inside the watched folder: %v", err)
	}
}

func TestTemplateAndRootProblems(t *testing.T) {
	for template, problem := range map[string]string{
		`{name}`: "", `a\{owner.tax_id | digits}`: "", `C:\a`: "write the path inside the destination folder, without the drive",
		`//`: "write the path inside the destination folder, without the drive", `a/../b`: "cannot use . or .. in the path",
		`{name`: "a { is not closed", `name}`: "a } has no matching {", `{}`: "{} is not a valid placeholder", `{owner.}`: "{owner.} is not a valid placeholder",
		`{na me}`: "{na me} is not a valid placeholder", `{name|title}`: "|title is not known; use |digits, |upper or |lower", ``: "write the path of the file inside the destination folder",
	} {
		if got := templateProblem(template); got != problem {
			t.Errorf("%q: %q", template, got)
		}
	}
	for root, valid := range map[string]bool{`D:\Clientes`: true, `D:/x`: true, `\\server\x`: true, "/srv": true, "D:": false, "srv": false, `D:\a\..\b`: false} {
		if (rootProblem(root) == "") != valid {
			t.Errorf("%q", root)
		}
	}
}

func TestLoopsBack(t *testing.T) {
	for _, one := range []struct {
		root, template string
		subfolders     bool
		loops          bool
	}{
		{`D:\in\done`, "{name}", true, true}, {`D:\in\done`, "{name}", false, false}, {`d:/IN/`, "{name}", false, true}, {`D:\in`, `x\{name}`, false, false}, {`D:\inside`, "{name}", true, false},
	} {
		given := &filing{Root: one.root, Accepted: &one.template}
		if given.loopsBack(`D:\in`, one.subfolders) != one.loops {
			t.Errorf("%+v", one)
		}
	}
}

func TestFoldersKeepOnlyOwnIDs(t *testing.T) {
	const own, foreign = "0192f0c4-7d0e-7a8a-9f3e-3c2b1a0d9e01", "0192f0c4-7d0e-7a8a-9f3e-3c2b1a0d9e02"
	owner := &entry{&connector{ID: "c"}, []folder{{ID: own}}}
	every := func(string) bool { return true }
	folders, err := checkFolders(owner, []folderBody{{ID: pointer(own), Name: "a", Path: "/a"}, {ID: pointer(own), Name: "b", Path: "/b"}, {ID: pointer(foreign), Name: "c", Path: "/c"}}, every)
	if err != nil || folders[0].ID != own || folders[1].ID == own || folders[2].ID == foreign {
		t.Errorf("%+v %v", folders, err)
	}
	_, err = checkFolders(owner, []folderBody{{Name: "a", Path: "/a"}, {Path: "/A", Filing: &destinationBody{filing: filing{Root: "x"}}}}, func(string) bool { return false })
	if !fault.Is(err, codeInvalid) || len(fault.From(err).Fields) != 5 {
		t.Errorf("%v", err)
	}
}
