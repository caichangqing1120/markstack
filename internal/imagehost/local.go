package imagehost

import (
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type LocalLayout string
type MediaNaming string

const (
	LayoutAssets    LocalLayout = "assets"
	LayoutDocument  LocalLayout = "document"
	LayoutDated     LocalLayout = "dated"
	LayoutCustom    LocalLayout = "custom"
	NamingHash      MediaNaming = "hash"
	NamingDateHash  MediaNaming = "date-hash"
	NamingUUID      MediaNaming = "uuid"
	NamingOriginal  MediaNaming = "original"
	NamingTimestamp MediaNaming = "timestamp"
	NamingDocument  MediaNaming = "document"
)

var ErrLocalAuthorization = errors.New("select and authorize the custom image directory before importing")

// AuthorizedRoots are granted by an explicit folder picker on this machine.
// Editing CustomDirectory alone never grants access to another absolute root.
type LocalConfig struct {
	Layout          LocalLayout `json:"layout,omitempty"`
	Naming          MediaNaming `json:"naming,omitempty"`
	CustomDirectory string      `json:"customDirectory,omitempty"`
	AuthorizedRoots []string    `json:"authorizedRoots,omitempty"`
}

type LocalTarget struct{ Directory, Filename, AuthorizedRoot string }

func (cfg LocalConfig) validate() error {
	switch cfg.Layout {
	case "", LayoutAssets, LayoutDocument, LayoutDated, LayoutCustom:
	default:
		return configError("invalid local image layout")
	}
	switch cfg.Naming {
	case "", NamingHash, NamingDateHash, NamingUUID, NamingOriginal, NamingTimestamp, NamingDocument:
	default:
		return configError("invalid image naming rule")
	}
	if len(cfg.AuthorizedRoots) > 16 {
		return configError("too many authorized image directories")
	}
	for _, root := range cfg.AuthorizedRoots {
		if !filepath.IsAbs(root) || filepath.Clean(root) != root || strings.ContainsFunc(root, unicode.IsControl) {
			return configError("invalid authorized image directory")
		}
	}
	if cfg.Layout == LayoutCustom {
		value := cfg.CustomDirectory
		if strings.HasPrefix(value, `.\`) {
			value = strings.ReplaceAll(value, `\`, "/")
		}
		for _, component := range strings.Split(strings.ReplaceAll(value, `\`, "/"), "/") {
			if component == ".." {
				return configError("image directory contains parent traversal")
			}
		}
		if strings.HasPrefix(strings.ReplaceAll(value, `\`, "/"), "//") {
			return configError("network image directories are unsupported")
		}
		if value == "" || !utf8.ValidString(value) || len(value) > 4096 || strings.ContainsAny(value, "<>\"|?*\x00") || strings.ContainsFunc(value, unicode.IsControl) {
			return configError("choose a custom image directory")
		}
		if !filepath.IsAbs(value) && (!filepath.IsLocal(filepath.FromSlash(value)) || strings.Contains(value, "\\") || strings.Contains(value, ":")) {
			return configError("custom image directory must be local or explicitly selected")
		}
	}
	return nil
}

func (cfg LocalConfig) Target(documentPath, original string, data []byte, when time.Time) (LocalTarget, error) {
	if err := cfg.validate(); err != nil {
		return LocalTarget{}, err
	}
	docName := safeMediaName(strings.TrimSuffix(filepath.Base(documentPath), filepath.Ext(documentPath)))
	target := LocalTarget{Directory: "assets"}
	switch cfg.Layout {
	case LayoutDocument:
		target.Directory = docName + ".assets"
	case LayoutDated:
		target.Directory = "assets/" + when.Format("2006/01")
	case LayoutCustom:
		if filepath.IsAbs(cfg.CustomDirectory) {
			chosen := filepath.Clean(cfg.CustomDirectory)
			for _, root := range cfg.AuthorizedRoots {
				if root == chosen {
					target.AuthorizedRoot = root
					break
				}
			}
			if target.AuthorizedRoot == "" {
				return LocalTarget{}, ErrLocalAuthorization
			}
			target.Directory = "."
		} else {
			value := cfg.CustomDirectory
			if strings.HasPrefix(value, `.\`) {
				value = strings.ReplaceAll(value, `\`, "/")
			}
			target.Directory = filepath.ToSlash(filepath.Clean(filepath.FromSlash(value)))
		}
	}
	ext := strings.ToLower(path.Ext(strings.ReplaceAll(original, "\\", "/")))
	if ext == ".jpeg" {
		ext = ".jpg"
	}
	switch ext {
	case ".png", ".jpg", ".gif", ".webp", ".svg":
	default:
		return LocalTarget{}, ErrImage
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(data))
	name := digest
	switch cfg.Naming {
	case NamingDateHash:
		name = when.Format("20060102-150405") + "-" + digest[:8]
	case NamingUUID:
		var value [16]byte
		if _, err := rand.Read(value[:]); err != nil {
			return LocalTarget{}, err
		}
		value[6] = value[6]&0x0f | 0x40
		value[8] = value[8]&0x3f | 0x80
		name = fmt.Sprintf("%x-%x-%x-%x-%x", value[:4], value[4:6], value[6:8], value[8:10], value[10:])
	case NamingOriginal:
		name = safeMediaName(strings.TrimSuffix(filepath.Base(original), filepath.Ext(original)))
	case NamingTimestamp:
		name = fmt.Sprintf("%d", when.UnixMilli())
	case NamingDocument:
		name = docName + "-" + digest[:8]
	}
	target.Filename = name + ext
	return target, nil
}

func safeMediaName(value string) string {
	value = strings.Map(func(char rune) rune {
		if unicode.IsControl(char) || strings.ContainsRune(`/\\<>:"|?*`, char) {
			return '-'
		}
		return char
	}, value)
	value = strings.Trim(value, " .")
	for len(value) > 140 {
		_, size := utf8.DecodeLastRuneInString(value)
		value = value[:len(value)-size]
	}
	if value == "" {
		return "image"
	}
	stem := strings.ToUpper(strings.SplitN(value, ".", 2)[0])
	if stem == "CON" || stem == "PRN" || stem == "AUX" || stem == "NUL" || len(stem) == 4 && (strings.HasPrefix(stem, "COM") || strings.HasPrefix(stem, "LPT")) && stem[3] >= '0' && stem[3] <= '9' {
		value = "image-" + value
	}
	return value
}
