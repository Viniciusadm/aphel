package assistant

import (
	"cmp"
	"strings"
)

type callback struct {
	id      string
	data    string
	message *int64
}

type voice struct {
	file    string
	kind    string
	name    string
	seconds int64
	size    int64
}

type update struct {
	chat     string
	chatName *string
	text     string
	audio    *voice
	pressed  *callback
}

var audioExtensions = map[string]string{
	"audio/mpeg": "mp3", "audio/mp4": "m4a", "audio/aac": "m4a", "audio/x-m4a": "m4a", "audio/wav": "wav", "audio/x-wav": "wav", "audio/webm": "webm", "audio/flac": "flac",
}

func textIn(values map[string]any, key string) string {
	written, _ := values[key].(string)
	return written
}

func idIn(values map[string]any, key string) string {
	switch values[key].(type) {
	case string, int64, uint64, float64:
		return asText(values[key])
	}
	return ""
}

func audioIn(message map[string]any) *voice {
	item, recorded := message["voice"]
	if !recorded {
		item = message["audio"]
	}
	about := mapIn(item)
	found := &voice{file: textIn(about, "file_id"), kind: "audio/ogg", name: textIn(about, "file_name")}
	if _, given := about["file_id"].(string); !given {
		return nil
	}
	if kind := textIn(about, "mime_type"); !recorded && strings.HasPrefix(kind, "audio/") {
		found.kind = kind
	}
	if strings.TrimSpace(found.name) == "" {
		found.name = "voice." + cmp.Or(audioExtensions[found.kind], "ogg")
	}
	seconds, _ := about["duration"].(int64)
	size, _ := about["file_size"].(int64)
	found.seconds, found.size = max(seconds, 0), max(size, 0)
	return found
}

func personIn(from map[string]any) *string {
	name := strings.TrimSpace(strings.TrimSpace(textIn(from, "first_name")) + " " + strings.TrimSpace(textIn(from, "last_name")))
	if username := strings.TrimSpace(textIn(from, "username")); name == "" && username != "" {
		name = "@" + username
	}
	if name == "" {
		return nil
	}
	return &name
}

func privateChat(message map[string]any) string {
	chat := mapIn(message["chat"])
	if chat["type"] != "private" {
		return ""
	}
	return idIn(chat, "id")
}

func readUpdate(received map[string]any) *update {
	if written, pressed := received["callback_query"]; pressed {
		about := mapIn(written)
		message := mapIn(about["message"])
		found := &update{chat: privateChat(message), chatName: personIn(mapIn(about["from"])), pressed: &callback{id: idIn(about, "id"), data: textIn(about, "data")}}
		if number, given := message["message_id"].(int64); given {
			found.pressed.message = &number
		}
		if found.chat == "" || found.pressed.id == "" {
			return nil
		}
		return found
	}
	message := mapIn(received["message"])
	written, plain := message["text"]
	if !plain {
		written = message["caption"]
	}
	body, _ := written.(string)
	found := &update{chat: privateChat(message), chatName: personIn(mapIn(message["from"])), text: strings.TrimSpace(body), audio: audioIn(message)}
	if found.chat == "" {
		return nil
	}
	return found
}
