package change

type PublicResource struct {
	Key     string
	Schema  string
	Payload bool
	Nested  map[string]string
}

type Previous struct {
	Changes bool
	Field   string
	From    string
	Fields  map[string]string
}

type PublicEvent struct {
	Type        string
	Resource    PublicResource
	Description string
	Previous    *Previous
	Deleted     bool
	Verbatim    bool
	Context     []string
}

var customRecord = PublicResource{Key: "custom_record", Schema: "CustomRecordResponse"}

var CustomEvents = []PublicEvent{
	{Type: "custom.<key>.created", Resource: customRecord, Description: "A record of a custom object was created"},
	{Type: "custom.<key>.updated", Resource: customRecord, Description: "Fields of a record of a custom object changed", Previous: &Previous{Changes: true}},
	{Type: "custom.<key>.deleted", Resource: customRecord, Description: "A record of a custom object was deleted", Deleted: true},
	{Type: "custom.<key>.archived", Resource: customRecord, Description: "A record of a custom object was archived"},
	{Type: "custom.<key>.unarchived", Resource: customRecord, Description: "A record of a custom object was unarchived"},
}
