package subtitle

import (
	"os"
	"path/filepath"
	"strings"
)

// DefaultModelID is the model selected on a fresh install: large-v3-turbo
// offers the best speed/quality trade-off and is small enough to download on
// demand without bloating the Windows distribution.
const DefaultModelID = "large-v3-turbo"

// ModelFile is one immutable file of a CTranslate2 model repository. Size and
// SHA-256 are pinned so a mirror or upstream change cannot silently swap model
// weights.
type ModelFile struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// ModelSpec describes one downloadable faster-whisper model. Repo is the
// repository path used on both ModelScope and Hugging Face.
type ModelSpec struct {
	ID          string      `json:"id"`
	Label       string      `json:"label"`
	Description string      `json:"description"`
	Recommended bool        `json:"recommended"`
	Repo        string      `json:"repo"`
	Files       []ModelFile `json:"files"`
}

// DefaultModelCatalog lists the model tiers the settings page exposes. File
// sizes and hashes were read from ModelScope's repository API (which mirrors
// the corresponding Hugging Face LFS objects).
func DefaultModelCatalog() []ModelSpec {
	return []ModelSpec{
		{
			ID:          "large-v3-turbo",
			Label:       "Large v3 Turbo",
			Description: "速度与识别质量平衡，推荐大多数 NVIDIA GPU 机器使用。",
			Recommended: true,
			Repo:        "mobiuslabsgmbh/faster-whisper-large-v3-turbo",
			Files: []ModelFile{
				{Name: "config.json", Size: 2263, SHA256: "b0253ea6c0d3bea6b1e19e91a02acfd3b53f4467362efcb5a3e6b16c9b3a9b7e"},
				{Name: "preprocessor_config.json", Size: 340, SHA256: "7ccc62c6f2765af1f3b46c00c9b5894426835a05021c8b9c01eecb6dfb542711"},
				{Name: "tokenizer.json", Size: 2710337, SHA256: "297b13372ac43916285644fb9687add3cc62ee2a1adb60da3dc25cc94c1871fd"},
				{Name: "vocabulary.json", Size: 1068114, SHA256: "c69260f2ab26d659b7c398f9a2b2b48ed0df16c3b47d7326782fd9cba71690c1"},
				{Name: "model.bin", Size: 1617884929, SHA256: "e76620f83d5f5b69efd3d87e3dc180c1bd21df9fbebacfd4335e5e1efcc018da"},
			},
		},
		{
			ID:          "large-v3",
			Label:       "Large v3",
			Description: "识别质量最高，占用显存与时间明显更多。",
			Repo:        "Systran/faster-whisper-large-v3",
			Files: []ModelFile{
				{Name: "config.json", Size: 2394, SHA256: "a9306624f5ec14270a014b647e5c316b6e03a662c369758d1b90697a7b0655b9"},
				{Name: "preprocessor_config.json", Size: 340, SHA256: "7ccc62c6f2765af1f3b46c00c9b5894426835a05021c8b9c01eecb6dfb542711"},
				{Name: "tokenizer.json", Size: 2480617, SHA256: "6d8cbd7cd0d8d5815e478dac67b85a26bbe77c1f5e0c6d76d1ce2abc0e5f21ca"},
				{Name: "vocabulary.json", Size: 1068114, SHA256: "c69260f2ab26d659b7c398f9a2b2b48ed0df16c3b47d7326782fd9cba71690c1"},
				{Name: "model.bin", Size: 3087284237, SHA256: "69f74147e3334731bc3a76048724833325d2ec74642fb52620eda87352e3d4f1"},
			},
		},
		{
			ID:          "medium",
			Label:       "Medium",
			Description: "低显存或纯 CPU 可用，速度较慢。",
			Repo:        "Systran/faster-whisper-medium",
			Files: []ModelFile{
				{Name: "config.json", Size: 2257, SHA256: "3622a2ddc41ec0e0fd4e68c13c6830f03b90c38d89aaad184de02c8c642cf807"},
				{Name: "tokenizer.json", Size: 2203239, SHA256: "fb7b63191e9bb045082c79fd742a3106a12c99513ab30df4a0d47fa6cb6fd0ab"},
				{Name: "vocabulary.txt", Size: 459861, SHA256: "34ce3fe1c5041027b3f8d42912270993f986dbc4bb34cf27f951e34a1e453913"},
				{Name: "model.bin", Size: 1527906378, SHA256: "9b45e1009dcc4ab601eff815b61d80e60ce3fd8c74c1a14f4a282258286b51ae"},
			},
		},
		{
			ID:          "small",
			Label:       "Small",
			Description: "低配 CPU 兜底，速度最快但质量较低。",
			Repo:        "Systran/faster-whisper-small",
			Files: []ModelFile{
				{Name: "config.json", Size: 2370, SHA256: "b55496ac7940a7ae47d2c01eab40edfd8701feec1229d9cce3b40014383fb828"},
				{Name: "tokenizer.json", Size: 2203239, SHA256: "fb7b63191e9bb045082c79fd742a3106a12c99513ab30df4a0d47fa6cb6fd0ab"},
				{Name: "vocabulary.txt", Size: 459861, SHA256: "34ce3fe1c5041027b3f8d42912270993f986dbc4bb34cf27f951e34a1e453913"},
				{Name: "model.bin", Size: 483546902, SHA256: "3e305921506d8872816023e4c273e75d2419fb89b24da97b4fe7bce14170d671"},
			},
		},
	}
}

// ModelSpecByID returns the catalog entry for id.
func ModelSpecByID(id string) (ModelSpec, bool) {
	id = strings.TrimSpace(id)
	for _, spec := range DefaultModelCatalog() {
		if spec.ID == id {
			return spec, true
		}
	}
	return ModelSpec{}, false
}

// TotalSize is the sum of all file sizes in the model.
func (s ModelSpec) TotalSize() int64 {
	var total int64
	for _, f := range s.Files {
		total += f.Size
	}
	return total
}

// ModelDir is the directory under the Muse data root that owns downloaded
// models. Each catalog model lives in models/<id>/.
func ModelDir(dataDir, modelID string) string {
	return filepath.Join(dataDir, RelativeDir, "models", strings.TrimSpace(modelID))
}

// modelFilesPresent reports whether dir contains every file in spec with the
// pinned size. Completed downloads are only renamed into place after SHA-256
// verification, so size + presence is enough for the cheap readiness check.
func modelFilesPresent(dir string, spec ModelSpec) bool {
	for _, file := range spec.Files {
		info, err := os.Stat(filepath.Join(dir, file.Name))
		if err != nil || info.IsDir() || info.Size() != file.Size {
			return false
		}
	}
	return true
}

// validModelDir reports whether dir looks like a usable CTranslate2 model
// directory supplied by the user (custom path). It does not require the
// catalog's exact file list because old or custom conversions may differ.
func validModelDir(dir string) bool {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return false
	}
	required := []string{"config.json", "model.bin", "tokenizer.json"}
	for _, name := range required {
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil || info.IsDir() || info.Size() <= 0 {
			return false
		}
	}
	for _, name := range []string{"vocabulary.json", "vocabulary.txt"} {
		if info, err := os.Stat(filepath.Join(dir, name)); err == nil && !info.IsDir() && info.Size() > 0 {
			return true
		}
	}
	return false
}
