package ai

import "aphel/module"

const (
	Key             = "ai"
	CodeUnavailable = "ai_unavailable"
	PluginTask      = "ai.plugin"
	TranscribeTask  = "ai.transcribe"
)

var Contract = module.Contract{Name: "ai", Version: "2.1.0", Keys: []module.ContractKey{
	{Key: "ai.task", Kind: module.ExtensionPointKey, Description: "Kinds of AI work a module performs (classify, summarize, transcribe...), each with a default model tier the organization routes to its providers"},
	{Key: "ai.gateway", Kind: module.ExtensionPointKey, Description: "Completions, structured output, tool calls, embeddings and transcription routed by task to the configured providers, with fallback, limits and a cost log"},
	{Key: "ai.context_source", Kind: module.ExtensionPointKey, Description: "Sections a module adds to the context the AI sees about a record (notes, related records, deadlines...), cleaned of sensitive and, when the organization says so, personal fields"},
	{Key: "ai.record_context", Kind: module.ExtensionPointKey, Description: "The context of one record for a prompt: its readable fields plus every applicable context section, with the records it came from"},
	{Key: "ai.vector_index", Kind: module.ExtensionPointKey, Description: "Texts embedded by the routed embedding model, kept per collection and group, and searched by meaning"},
	{Key: "ai.vector_source", Kind: module.ExtensionPointKey, Description: "A collection owner that can hand back all its texts, so the index is rebuilt when the embedding model changes"},
	{Key: "ai.complete", Kind: module.OperationKey, Description: "Free completion for plugins under the ai.plugin task: { system?, prompt? | messages?, max_tokens?, temperature? } -> { text, model }"},
	{Key: "ai.summary", Kind: module.OperationKey, Description: "Summary of a contact, company or deal: { record_type, record_id } -> { summary, sources, model }"},
	{Key: "ai.next_actions", Kind: module.OperationKey, Description: "Suggested next actions for a record: { record_type, record_id } -> { actions, sources, model }"},
	{Key: "ai.compose", Kind: module.OperationKey, Description: "Draft a note, email or message about a record: { record_type, record_id, kind, instructions? } -> { subject?, body, model }"},
}}

type Tier string

const (
	Fast          Tier = "fast"
	Strong        Tier = "strong"
	LongContext   Tier = "long_context"
	Embedding     Tier = "embedding"
	Transcription Tier = "transcription"
)

var Tiers = []Tier{Fast, Strong, LongContext, Embedding, Transcription}

func (Tier) Choices() []string {
	return []string{"fast", "strong", "long_context", "embedding", "transcription"}
}

func (t Tier) Needs() Capability {
	switch t {
	case Embedding:
		return Embeds
	case Transcription:
		return Transcribes
	}
	return Chats
}

type Capability string

const (
	Chats       Capability = "chat"
	UsesTools   Capability = "tools"
	Structures  Capability = "structured"
	Embeds      Capability = "embeddings"
	Transcribes Capability = "transcription"
	ReadsFiles  Capability = "files"
)

var Capabilities = []Capability{Chats, UsesTools, Structures, Embeds, Transcribes, ReadsFiles}

func (Capability) Choices() []string {
	return []string{"chat", "tools", "structured", "embeddings", "transcription", "files"}
}

type Task struct {
	Key     string
	Tier    Tier
	LabelPT string
	LabelEN string
}
