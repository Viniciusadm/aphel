package connectors

import (
	"fmt"
	"slices"
	"strings"

	"aphel/clock"
	"aphel/fault"
)

func (f *folder) filing() *filing {
	if f.Root == nil {
		return nil
	}
	return &filing{*f.Root, f.Accepted, f.Unaccepted}
}

func optional(written *string) *string {
	if written == nil || strings.TrimSpace(*written) == "" {
		return nil
	}
	trimmed := strings.TrimSpace(*written)
	return &trimmed
}

func pathProblem(path string, judge func(string) string) string {
	if len([]rune(path)) > longestPath {
		return fmt.Sprintf("write a path with up to %d characters", longestPath)
	}
	return judge(path)
}

func (f *folder) file(input *destinationBody, index int, problems *fault.Problems) {
	if input == nil {
		return
	}
	given := &filing{strings.TrimSpace(input.Root), optional(input.Accepted), optional(input.Unaccepted)}
	if given.Accepted == nil && given.Unaccepted == nil {
		if given.Root != "" {
			problems.Check(positionOf(index, "filing.accepted"), "write where accepted files go, or where pending and rejected files go")
		}
		return
	}
	problems.Check(positionOf(index, "filing.root"), pathProblem(given.Root, rootProblem))
	if given.Accepted != nil {
		problems.Check(positionOf(index, "filing.accepted"), pathProblem(*given.Accepted, templateProblem))
	}
	if given.Unaccepted != nil {
		problems.Check(positionOf(index, "filing.unaccepted"), pathProblem(*given.Unaccepted, templateProblem))
	}
	if given.loopsBack(f.Path, f.Subfolders) {
		problems.Check(positionOf(index, "filing.root"), "choose a destination outside the watched folder, or the connector would read the moved files again")
	}
	f.Root, f.Accepted, f.Unaccepted = &given.Root, given.Accepted, given.Unaccepted
}

func checkFolders(owner *entry, inputs []folderBody, offered func(intake string) bool) ([]folder, error) {
	var problems fault.Problems
	if len(inputs) > mostFolders {
		problems.Check("folders", fmt.Sprintf("a connector watches at most %d folders", mostFolders))
	}
	folders := make([]folder, 0, len(inputs))
	for index, input := range inputs {
		one := folder{
			ID: keptID(owner, input.ID, folders), ConnectorID: owner.ID, Name: strings.TrimSpace(input.Name), Path: strings.TrimSpace(input.Path),
			Intake: input.Intake, Subfolders: input.Subfolders, Enabled: input.Enabled == nil || *input.Enabled, Position: index,
		}
		if one.Name == "" || len([]rune(one.Name)) > longestName {
			problems.Check(positionOf(index, "name"), fmt.Sprintf("write a name with up to %d characters", longestName))
		}
		if one.Path == "" || len([]rune(one.Path)) > longestPath {
			problems.Check(positionOf(index, "path"), `write the folder path on the agent's computer, for example D:\Documentos`)
		} else if slices.ContainsFunc(folders, func(other folder) bool { return strings.EqualFold(other.Path, one.Path) }) {
			problems.Check(positionOf(index, "path"), "is listed twice")
		}
		if !offered(input.Intake) {
			problems.Check(positionOf(index, "intake"), "choose where the files of this folder go")
		}
		one.file(input.Filing, index, &problems)
		folders = append(folders, one)
	}
	if len(problems) > 0 {
		return nil, invalid("invalid folders", problems...)
	}
	return folders, nil
}

func keptID(owner *entry, written *string, used []folder) string {
	if written != nil {
		same := func(id string) func(folder) bool { return func(one folder) bool { return one.ID == id } }
		if id, valid := clock.ParseID(*written); valid && slices.ContainsFunc(owner.folders, same(id)) && !slices.ContainsFunc(used, same(id)) {
			return id
		}
	}
	return clock.NewID()
}
