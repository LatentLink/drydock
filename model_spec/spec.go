// Package model_spec defines and validates Drydock's drydock-model/v1
// model-artifact specification. It is a pure core package: it imports only the
// standard library and never constructs Quay engine descriptors.
package model_spec

// SchemaVersion is the required schema_version value for drydock-model/v1.
const SchemaVersion = "drydock-model/v1"

// Spec is a Drydock model-artifact specification.
type Spec struct {
	SchemaVersion string        `json:"schema_version"`
	Source        string        `json:"source"`
	ModelID       string        `json:"model_id"`
	Version       string        `json:"version"`
	Variant       string        `json:"variant,omitempty"`
	Format        string        `json:"format"`
	Quantization  string        `json:"quantization,omitempty"`
	ArtifactPath  string        `json:"artifact_path"`
	Hash          string        `json:"hash"`
	Tokenizer     *Tokenizer    `json:"tokenizer,omitempty"`
	ChatTemplate  *ChatTemplate `json:"chat_template,omitempty"`
	License       *License      `json:"license,omitempty"`
	Provenance    Provenance    `json:"provenance"`
	Artifacts     []Artifact    `json:"artifacts"`
}

// Artifact describes one prepared artifact belonging to a model spec.
type Artifact struct {
	ID           string `json:"id"`
	Kind         string `json:"kind"`
	Platform     string `json:"platform"`
	Format       string `json:"format"`
	Quantization string `json:"quantization,omitempty"`
	Digest       string `json:"digest"`
	Location     string `json:"location"`
	SizeBytes    int64  `json:"size_bytes"`
}

// Provenance records redacted source and upstream metadata for a spec.
type Provenance struct {
	Source  string `json:"source"`
	Version string `json:"version,omitempty"`
	Digest  string `json:"digest,omitempty"`
	Notes   string `json:"notes,omitempty"`
}

// Tokenizer records model tokenizer metadata as inputs to engine adapter
// configuration and verification.
type Tokenizer struct {
	Name      string `json:"name"`
	Version   string `json:"version,omitempty"`
	VocabSize int    `json:"vocab_size"`
	Digest    string `json:"digest"`
}

// ChatTemplate records model chat-template metadata.
type ChatTemplate struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
	Format  string `json:"format,omitempty"`
	Digest  string `json:"digest"`
}

// License records model license metadata.
type License struct {
	SPDX string `json:"spdx,omitempty"`
	Name string `json:"name,omitempty"`
	URL  string `json:"url,omitempty"`
}
