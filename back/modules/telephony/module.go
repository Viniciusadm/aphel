package telephony

import (
	"aphel/change"
	"aphel/contracts/configuration"
	cleanup "aphel/contracts/reference_cleanup"
	"aphel/contracts/tasks"
	"aphel/contracts/telephony"
	"aphel/contracts/views"
	"aphel/files"
	"aphel/jobs"
	"aphel/module"
	"aphel/record"
)

const (
	key               = "telephony"
	settingTranscribe = "transcribe_calls"
	settingKeepAudio  = "keep_audio_after_transcription"
)

var Module = module.Module{
	Key:         key,
	Name:        "Calls",
	Description: "Call logging as tasks, call outcomes, call sessions, telephony providers and the calls report",
	Requires:    []string{"tasks", "people", "saved_views"},
	Contracts:   []module.Contract{telephony.Contract},
	Routes:      routes,
	Tables:      []string{"activity_calls", "call_outcomes", "call_session_items", "call_sessions"},
	Settings: []module.Setting{
		{
			Key: settingTranscribe, Kind: module.Boolean, Default: true, Label: "Transcrever gravações de ligações",
			Help: "Usa a camada de IA (tarefa de transcrição) para transformar a gravação de cada ligação em texto",
		},
		{
			Key: settingKeepAudio, Kind: module.Boolean, Default: false, Label: "Guardar a gravação depois de transcrita",
			Help: "Desligado, o arquivo de áudio da ligação é apagado assim que a transcrição dá certo; fica só o texto",
		},
	},
	Jobs: map[string]jobs.Handler{transcribeJob: transcribe},
	Public: []change.PublicEvent{
		{Type: telephony.CallLogged, Resource: tasks.Resource, Description: "A call was logged as an activity (details in `call`: direction, outcome, duration)"},
		{Type: telephony.CallUpdated, Resource: tasks.Resource, Description: "The details of a logged call changed", Previous: &change.Previous{Changes: true}},
		{Type: telephony.CallTranscribed, Resource: tasks.Resource, Description: "The recording of a call was transcribed (`transcript` holds the first 2,000 characters)"},
	},
	Extensions: []any{
		telephony.Providers(available), configuration.Section(section{}),
		files.Reference{Table: "activity_calls", Column: "recording_file_id"},
		&cleanup.Reference{Kinds: []string{views.Saved}, Removed: viewRemoved},
		&record.Hooks{Types: []string{tasks.Record}, Showing: attachCalls, Purged: taskPurged},
		logOperation, eventOperation,
	},
	Migrations: []module.Migration{
		{Version: 1, Description: "create call outcomes", File: "0001_create_call_outcomes.sql"},
		{Version: 2, Description: "create activity calls", File: "0002_create_activity_calls.sql"},
		{Version: 3, Description: "create call sessions", File: "0003_create_call_sessions.sql"},
		{Version: 4, Description: "add call transcripts", File: "0004_add_call_transcripts.sql"},
	},
}
