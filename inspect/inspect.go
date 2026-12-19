// Package inspect extracts v1 text-model metadata from a prepared local model
// artifact directory. It is a stdlib-only core package and never emits Quay
// engine descriptors or performs network access.
package inspect

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"

	"github.com/LatentLink/drydock/model_spec"
)

const maxMetadataBytes = 4 << 20

// Metadata is the inspected model metadata.
type Metadata struct {
	ModelType    string                   `json:"model_type"`
	Architecture string                   `json:"architecture,omitempty"`
	VocabSize    int                      `json:"vocab_size,omitempty"`
	TextOnly     bool                     `json:"text_only"`
	Tokenizer    *model_spec.Tokenizer    `json:"tokenizer,omitempty"`
	ChatTemplate *model_spec.ChatTemplate `json:"chat_template,omitempty"`
	License      *model_spec.License      `json:"license,omitempty"`
	Provenance   *model_spec.Provenance   `json:"provenance,omitempty"`
}

type configFile struct {
	ModelType     string          `json:"model_type"`
	Architectures []string        `json:"architectures"`
	VocabSize     int             `json:"vocab_size"`
	Modalities    []string        `json:"modalities"`
	VisionConfig  json.RawMessage `json:"vision_config"`
	AudioConfig   json.RawMessage `json:"audio_config"`
	VideoConfig   json.RawMessage `json:"video_config"`
	License       json.RawMessage `json:"license"`
	NameOrPath    string          `json:"_name_or_path"`
}

type tokenizerConfigFile struct {
	TokenizerClass string          `json:"tokenizer_class"`
	ChatTemplate   json.RawMessage `json:"chat_template"`
}

// LoadDir inspects a local model artifact directory.
func LoadDir(dir string) (Metadata, error) {
	if strings.TrimSpace(dir) == "" {
		return Metadata{}, errors.New("inspect: model directory must not be empty")
	}
	return Inspect(os.DirFS(dir))
}

// Inspect extracts metadata from an artifact filesystem.
func Inspect(fsys fs.FS) (Metadata, error) {
	if fsys == nil {
		return Metadata{}, errors.New("inspect: artifact filesystem is required")
	}
	configData, err := readLimited(fsys, "config.json")
	if err != nil {
		return Metadata{}, fmt.Errorf("inspect: config.json: %w", err)
	}
	var config configFile
	if err := json.Unmarshal(configData, &config); err != nil {
		return Metadata{}, errors.New("inspect: config.json is malformed")
	}
	if err := textOnlyGuard(config); err != nil {
		return Metadata{}, err
	}
	architecture := config.ModelType
	if len(config.Architectures) > 0 && config.Architectures[0] != "" {
		architecture = config.Architectures[0]
	}
	if strings.TrimSpace(config.ModelType) == "" && strings.TrimSpace(architecture) == "" {
		return Metadata{}, errors.New("inspect: config.json must declare model_type or architectures")
	}
	metadata := Metadata{
		ModelType:    config.ModelType,
		Architecture: architecture,
		VocabSize:    config.VocabSize,
		TextOnly:     true,
	}
	if metadata.ModelType == "" {
		metadata.ModelType = architecture
	}
	metadata.Tokenizer, metadata.ChatTemplate, err = inspectTokenizer(fsys, config, configData)
	if err != nil {
		return Metadata{}, err
	}
	license, err := inspectLicense(fsys, config)
	if err != nil {
		return Metadata{}, err
	}
	if strings.TrimSpace(license.SPDX) != "" || strings.TrimSpace(license.Name) != "" || strings.TrimSpace(license.URL) != "" {
		metadata.License = &license
	}
	if strings.TrimSpace(config.NameOrPath) != "" {
		metadata.Provenance = &model_spec.Provenance{Source: config.NameOrPath}
	}
	return metadata, nil
}

func textOnlyGuard(config configFile) error {
	for _, raw := range [][]byte{config.VisionConfig, config.AudioConfig, config.VideoConfig} {
		if len(bytes.TrimSpace(raw)) > 0 && string(bytes.TrimSpace(raw)) != "null" {
			return errors.New("inspect: multimodal/vision/audio/video model is not supported in text-only v1")
		}
	}
	for _, modality := range config.Modalities {
		if strings.ToLower(strings.TrimSpace(modality)) != "text" {
			return fmt.Errorf("inspect: unsupported modality %q (v1 is text-only)", modality)
		}
	}
	identity := strings.ToLower(config.ModelType + " " + strings.Join(config.Architectures, " "))
	for _, marker := range []string{"vision", "vlm", "vla", "multimodal", "audio", "video", "image", "llava", "paligemma", "idefics", "pixtral", "_vl", "-vl"} {
		if strings.Contains(identity, marker) {
			return errors.New("inspect: multimodal/vision model is not supported in text-only v1")
		}
	}
	return nil
}

func inspectTokenizer(fsys fs.FS, config configFile, configData []byte) (*model_spec.Tokenizer, *model_spec.ChatTemplate, error) {
	var tokenizerConfig *tokenizerConfigFile
	var tokenizerConfigData []byte
	if data, found, err := readOptional(fsys, "tokenizer_config.json"); err != nil {
		return nil, nil, err
	} else if found {
		var parsed tokenizerConfigFile
		if err := json.Unmarshal(data, &parsed); err != nil {
			return nil, nil, errors.New("inspect: tokenizer_config.json is malformed")
		}
		tokenizerConfig = &parsed
		tokenizerConfigData = data
	}
	_, tokenizerJSONErr := fs.Stat(fsys, "tokenizer.json")
	tokenizerJSONExists := tokenizerJSONErr == nil
	if tokenizerJSONErr != nil && !errors.Is(tokenizerJSONErr, fs.ErrNotExist) {
		return nil, nil, errors.New("inspect: cannot inspect tokenizer.json")
	}
	var tokenizer *model_spec.Tokenizer
	if tokenizerConfig != nil && strings.TrimSpace(tokenizerConfig.TokenizerClass) != "" {
		tokenizer = &model_spec.Tokenizer{Name: tokenizerConfig.TokenizerClass, VocabSize: config.VocabSize, Digest: digestBytes(tokenizerConfigData)}
	} else if tokenizerJSONExists {
		tokenizerDigest, err := hashFSFile(fsys, "tokenizer.json")
		if err != nil {
			return nil, nil, errors.New("inspect: cannot hash tokenizer.json")
		}
		tokenizer = &model_spec.Tokenizer{Name: "tokenizer", VocabSize: config.VocabSize, Digest: tokenizerDigest}
	}

	fileTemplate, templateFound, err := readOptional(fsys, "chat_template.jinja")
	if err != nil {
		return nil, nil, err
	}
	var fileTemplateValue string
	if templateFound {
		if len(bytes.TrimSpace(fileTemplate)) == 0 {
			return nil, nil, errors.New("inspect: chat_template.jinja is empty")
		}
		fileTemplateValue = strings.TrimSpace(string(fileTemplate))
	}
	var configTemplate string
	if tokenizerConfig != nil && len(bytes.TrimSpace(tokenizerConfig.ChatTemplate)) > 0 && string(bytes.TrimSpace(tokenizerConfig.ChatTemplate)) != "null" {
		if err := json.Unmarshal(tokenizerConfig.ChatTemplate, &configTemplate); err != nil {
			return nil, nil, errors.New("inspect: tokenizer_config.json chat_template must be a string")
		}
		configTemplate = strings.TrimSpace(configTemplate)
	}
	if fileTemplateValue != "" && configTemplate != "" && fileTemplateValue != configTemplate {
		return nil, nil, errors.New("inspect: chat_template.jinja and tokenizer_config.json chat_template disagree")
	}
	var chatTemplate *model_spec.ChatTemplate
	switch {
	case fileTemplateValue != "":
		chatTemplate = &model_spec.ChatTemplate{Name: "chat_template", Format: "jinja", Digest: digestBytes(fileTemplate)}
	case configTemplate != "":
		chatTemplate = &model_spec.ChatTemplate{Name: "tokenizer_config", Format: "jinja", Digest: digestBytes(tokenizerConfigData)}
	}
	_ = configData
	return tokenizer, chatTemplate, nil
}

func inspectLicense(fsys fs.FS, config configFile) (model_spec.License, error) {
	if len(bytes.TrimSpace(config.License)) > 0 && string(bytes.TrimSpace(config.License)) != "null" {
		var text string
		if err := json.Unmarshal(config.License, &text); err == nil {
			if strings.TrimSpace(text) == "" {
				return model_spec.License{}, errors.New("inspect: config.json license must not be empty")
			}
			return model_spec.License{SPDX: strings.TrimSpace(text)}, nil
		}
		var license model_spec.License
		if err := json.Unmarshal(config.License, &license); err != nil {
			return model_spec.License{}, errors.New("inspect: config.json license is malformed")
		}
		if strings.TrimSpace(license.SPDX) == "" && strings.TrimSpace(license.Name) == "" {
			return model_spec.License{}, errors.New("inspect: config.json license must set spdx or name")
		}
		return license, nil
	}
	data, found, err := readOptional(fsys, "README.md")
	if err != nil {
		return model_spec.License{}, err
	}
	if !found {
		return model_spec.License{}, nil
	}
	license := frontmatterLicense(string(data))
	if license == "" {
		return model_spec.License{}, nil
	}
	return model_spec.License{SPDX: license}, nil
}

func frontmatterLicense(content string) string {
	lines := strings.Split(content, "\n")
	if len(lines) < 3 || strings.TrimSpace(lines[0]) != "---" {
		return ""
	}
	for _, line := range lines[1:] {
		if strings.TrimSpace(line) == "---" {
			break
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok || strings.TrimSpace(key) != "license" {
			continue
		}
		return strings.Trim(strings.TrimSpace(value), `"'`)
	}
	return ""
}

func digestBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func hashFSFile(fsys fs.FS, name string) (string, error) {
	file, err := fsys.Open(name)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hasher := sha256.New()
	if _, err := io.Copy(hasher, file); err != nil {
		return "", err
	}
	return "sha256:" + hex.EncodeToString(hasher.Sum(nil)), nil
}

func readLimited(fsys fs.FS, name string) ([]byte, error) {
	info, err := fs.Stat(fsys, name)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, errors.New("file is required")
		}
		return nil, errors.New("cannot stat file")
	}
	if info.Size() > maxMetadataBytes {
		return nil, errors.New("file exceeds metadata size limit")
	}
	data, err := fs.ReadFile(fsys, name)
	if err != nil {
		return nil, errors.New("cannot read file")
	}
	if len(data) > maxMetadataBytes {
		return nil, errors.New("file exceeds metadata size limit")
	}
	return data, nil
}

func readOptional(fsys fs.FS, name string) ([]byte, bool, error) {
	data, err := readLimited(fsys, name)
	if err != nil {
		if strings.Contains(err.Error(), "file is required") {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("inspect: %s: %w", name, err)
	}
	return data, true, nil
}
