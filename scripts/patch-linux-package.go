//go:build ignore

// Adds bundled-asset notices to Viva's Linux packages without extracting or
// rebuilding the executable. Both developer and release packaging use this path.
package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/md5"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

func main() {
	if len(os.Args) < 5 || (os.Args[2] != "arm64" && os.Args[2] != "amd64") {
		fmt.Fprintln(os.Stderr, "usage: go run scripts/patch-linux-package.go ROOT ARCH OUTPUT INPUT...")
		os.Exit(2)
	}
	if err := patchLinuxPackages(os.Args[1], os.Args[2], os.Args[3], os.Args[4:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func patchLinuxPackages(root, arch, output string, inputs []string) error {
	icon, err := os.ReadFile(filepath.Join(root, "internal/documenticon/markdown.svg"))
	if err != nil {
		return err
	}
	var notice bytes.Buffer
	provenance, err := os.ReadFile(filepath.Join(root, "THIRD-PARTY-NOTICES.txt"))
	if err != nil {
		return err
	}
	notice.Write(provenance)
	notice.WriteString("\nFull license texts\n\n")
	for _, item := range []struct{ title, file string }{
		{"Noto Sans SC Regular (PDF export)", "internal/bundledfont/font/OFL.txt"},
		{"JetBrains Mono (code font)", "assets/fonts/OFL.txt"},
		{"Open Sans", "assets/fonts/OpenSans-OFL.txt"},
		{"Lucide icons", "assets/lucide/LICENSE"},
		{"Markverse functional icons", "assets/markverse-icons/LICENSE"},
		{"MarkVerse multilingual message references", "internal/i18n/LICENSE.markverse"},
		{"SVG decoder (oksvg)", "assets/third-party/LICENSE.oksvg"},
		{"SVG rasterizer (rasterx)", "assets/third-party/LICENSE.rasterx"},
		{"Extended image codecs (golang.org/x/image)", "assets/third-party/LICENSE.x-image"},
		{"Derived mathematical glyph outlines", "assets/third-party/LICENSE.math-outlines"},
		{"Media dependency versions", "assets/third-party/NOTICE"},
	} {
		data, err := os.ReadFile(filepath.Join(root, item.file))
		if err != nil {
			return err
		}
		fmt.Fprintf(&notice, "%s\n\n%s\n", item.title, data)
	}
	if err := os.MkdirAll(output, 0o755); err != nil {
		return err
	}
	if info, err := os.Lstat(output); err != nil || !info.IsDir() {
		return fmt.Errorf("Linux output must be a directory, not a symlink: %s", output)
	}
	type artifact struct{ temporary, final string }
	var artifacts []artifact
	defer func() {
		for _, item := range artifacts {
			os.Remove(item.temporary)
		}
	}()
	for _, input := range inputs {
		final := filepath.Join(output, filepath.Base(input))
		if info, err := os.Lstat(final); err == nil && !info.Mode().IsRegular() {
			return fmt.Errorf("refusing to replace a nonregular Linux package: %s", final)
		} else if err != nil && !os.IsNotExist(err) {
			return err
		}
		file, err := os.CreateTemp(output, ".markstack-linux-*")
		if err != nil {
			return err
		}
		artifacts = append(artifacts, artifact{file.Name(), final})
		source, err := os.Open(input)
		if err == nil {
			switch {
			case strings.HasSuffix(input, ".deb"):
				err = patchDeb(source, file, arch, notice.Bytes(), icon)
			case strings.HasSuffix(input, ".tar.gz"):
				directory := strings.TrimSuffix(filepath.Base(input), ".tar.gz")
				err = patchData(source, file, directory+"/THIRD-PARTY-NOTICES.txt", notice.Bytes(), icon, nil)
			default:
				err = fmt.Errorf("unsupported Linux package: %s", input)
			}
			source.Close()
		}
		if err == nil {
			err = file.Chmod(0o644)
		}
		if closeErr := file.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return fmt.Errorf("%s: %w", filepath.Base(input), err)
		}
	}
	// All packages have passed validation before replacing any previous output.
	for _, item := range artifacts {
		if err := os.Rename(item.temporary, item.final); err != nil {
			return err
		}
	}
	return nil
}

type arMember struct {
	header []byte
	name   string
	data   *io.SectionReader
}

func readAR(file *os.File) ([]arMember, error) {
	magic := make([]byte, 8)
	if _, err := io.ReadFull(file, magic); err != nil || string(magic) != "!<arch>\n" {
		return nil, fmt.Errorf("invalid Debian ar archive")
	}
	var members []arMember
	for {
		header := make([]byte, 60)
		if _, err := io.ReadFull(file, header); err == io.EOF {
			return members, nil
		} else if err != nil {
			return nil, err
		}
		size, err := strconv.ParseInt(strings.TrimSpace(string(header[48:58])), 10, 64)
		if err != nil || size < 0 || string(header[58:]) != "`\n" {
			return nil, fmt.Errorf("invalid Debian ar member")
		}
		offset, err := file.Seek(0, io.SeekCurrent)
		if err != nil {
			return nil, err
		}
		members = append(members, arMember{header, strings.TrimSuffix(strings.TrimSpace(string(header[:16])), "/"), io.NewSectionReader(file, offset, size)})
		if _, err := file.Seek(size+size%2, io.SeekCurrent); err != nil {
			return nil, err
		}
	}
}

type tarEntry struct {
	header *tar.Header
	data   []byte
}

func patchDeb(input *os.File, output *os.File, arch string, notice, icon []byte) error {
	members, err := readAR(input)
	if err != nil {
		return err
	}
	var controls []tarEntry
	controlIndex, dataIndex := -1, -1
	for i, member := range members {
		switch member.name {
		case "control.tar.gz":
			controlIndex = i
			reader, err := gzip.NewReader(member.data)
			if err != nil {
				return err
			}
			tr := tar.NewReader(reader)
			for {
				header, err := tr.Next()
				if err == io.EOF {
					break
				}
				if err != nil {
					reader.Close()
					return err
				}
				data, err := io.ReadAll(tr)
				if err != nil {
					reader.Close()
					return err
				}
				controls = append(controls, tarEntry{header, data})
			}
			reader.Close()
		case "data.tar.gz":
			dataIndex = i
		}
	}
	if controlIndex < 0 || dataIndex < 0 {
		return fmt.Errorf("Debian package needs gzip control and data members")
	}
	checksums := map[string]string{}
	controlFile, sumsFile := -1, -1
	for i, entry := range controls {
		switch path.Clean(entry.header.Name) {
		case "control":
			controlFile = i
			text := string(entry.data)
			if !strings.Contains("\n"+text, "\nPackage: markstack\n") || !strings.Contains("\n"+text, "\nArchitecture: "+arch+"\n") {
				return fmt.Errorf("unexpected Debian package name or architecture")
			}
			lines := strings.Split(text, "\n")
			changed := 0
			for j, line := range lines {
				if strings.HasPrefix(line, "Installed-Size: ") {
					size, err := strconv.Atoi(strings.TrimPrefix(line, "Installed-Size: "))
					if err != nil {
						return err
					}
					lines[j] = fmt.Sprintf("Installed-Size: %d", size+(len(notice)+1023)/1024+2*((len(icon)+1023)/1024))
					changed++
				}
			}
			if changed != 1 {
				return fmt.Errorf("expected one Debian Installed-Size")
			}
			controls[i].data = []byte(strings.Join(lines, "\n"))
		case "md5sums":
			sumsFile = i
			for _, line := range strings.Split(strings.TrimSpace(string(entry.data)), "\n") {
				sum, name, ok := strings.Cut(line, "  ")
				if !ok || len(sum) != 32 {
					return fmt.Errorf("invalid Debian checksum line")
				}
				checksums[path.Clean(name)] = sum
			}
		}
	}
	if controlFile < 0 || sumsFile < 0 {
		return fmt.Errorf("Debian control or checksums missing")
	}
	data, err := os.CreateTemp(filepath.Dir(output.Name()), ".markstack-linux-data-*")
	if err != nil {
		return err
	}
	defer func() { data.Close(); os.Remove(data.Name()) }()
	if err := patchData(members[dataIndex].data, data, "usr/share/doc/markstack/copyright", notice, icon, checksums); err != nil {
		return err
	}
	var names []string
	for name := range checksums {
		names = append(names, name)
	}
	sort.Strings(names)
	var sums strings.Builder
	for _, name := range names {
		fmt.Fprintf(&sums, "%s  %s\n", checksums[name], name)
	}
	controls[sumsFile].data = []byte(sums.String())
	var control bytes.Buffer
	zw := gzip.NewWriter(&control)
	tw := tar.NewWriter(zw)
	for _, entry := range controls {
		entry.header.Size = int64(len(entry.data))
		if err := tw.WriteHeader(entry.header); err != nil {
			return err
		}
		if _, err := tw.Write(entry.data); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	dataSize, err := data.Seek(0, io.SeekCurrent)
	if err != nil {
		return err
	}
	if _, err := data.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if _, err := io.WriteString(output, "!<arch>\n"); err != nil {
		return err
	}
	for i, member := range members {
		var source io.Reader = member.data
		size := member.data.Size()
		switch i {
		case controlIndex:
			source, size = bytes.NewReader(control.Bytes()), int64(control.Len())
		case dataIndex:
			source, size = data, dataSize
		}
		if _, err := member.data.Seek(0, io.SeekStart); err != nil {
			return err
		}
		copy(member.header[48:58], fmt.Sprintf("%-10d", size))
		if _, err := output.Write(member.header); err != nil {
			return err
		}
		if _, err := io.CopyN(output, source, size); err != nil {
			return err
		}
		if size%2 != 0 {
			if _, err := io.WriteString(output, "\n"); err != nil {
				return err
			}
		}
	}
	return nil
}

func patchData(input io.Reader, output io.Writer, noticeName string, notice, icon []byte, checksums map[string]string) error {
	zr, err := gzip.NewReader(input)
	if err != nil {
		return err
	}
	defer zr.Close()
	zw := gzip.NewWriter(output)
	zw.Header = zr.Header
	tw := tar.NewWriter(zw)
	tr := tar.NewReader(zr)
	entries := map[string]byte{}
	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		name := path.Clean(header.Name)
		entries[name] = header.Typeflag
		original := md5.New()
		var source io.Reader = io.TeeReader(tr, original)
		var changed []byte
		if header.Typeflag == tar.TypeReg && strings.HasSuffix(name, ".desktop") {
			data, err := io.ReadAll(source)
			if err != nil {
				return err
			}
			changed = patchDesktop(data)
			header.Size = int64(len(changed))
			source = bytes.NewReader(changed)
		}
		if err := tw.WriteHeader(header); err != nil {
			return err
		}
		if _, err := io.Copy(tw, source); err != nil {
			return err
		}
		if expected, ok := checksums[name]; ok {
			if fmt.Sprintf("%x", original.Sum(nil)) != expected {
				return fmt.Errorf("checksum mismatch: %s", name)
			}
		}
		if changed != nil && checksums != nil {
			checksums[name] = fmt.Sprintf("%x", md5.Sum(changed))
		}
	}
	for name := range checksums {
		if _, found := entries[name]; !found {
			return fmt.Errorf("checksum refers to a missing payload: %s", name)
		}
	}
	modified := int64(0)
	if value := os.Getenv("SOURCE_DATE_EPOCH"); value != "" {
		modified, err = strconv.ParseInt(value, 10, 64)
		if err != nil {
			return err
		}
	}
	base := "usr/share"
	if checksums == nil {
		base = path.Join(path.Dir(noticeName), "share")
	}
	stamp := time.Unix(modified, 0)
	for _, name := range []string{noticeName, path.Join(base, "icons/hicolor/scalable/mimetypes/text-markdown.svg"), path.Join(base, "icons/hicolor/scalable/mimetypes/text-x-markdown.svg")} {
		if _, found := entries[name]; found {
			return fmt.Errorf("file already present in stock package: %s", name)
		}
		if err := writeParentDirs(tw, entries, name, stamp); err != nil {
			return err
		}
		payload := icon
		if name == noticeName {
			payload = notice
		}
		if err := tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(payload)), ModTime: stamp}); err != nil {
			return err
		}
		if _, err := tw.Write(payload); err != nil {
			return err
		}
		if checksums != nil {
			checksums[name] = fmt.Sprintf("%x", md5.Sum(payload))
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return zw.Close()
}

func writeParentDirs(tw *tar.Writer, entries map[string]byte, name string, stamp time.Time) error {
	var dir string
	for _, part := range strings.Split(path.Dir(name), "/") {
		dir = path.Join(dir, part)
		if kind, found := entries[dir]; found {
			if kind != tar.TypeDir {
				return fmt.Errorf("package path is not a directory: %s", dir)
			}
			continue
		}
		if err := tw.WriteHeader(&tar.Header{Name: dir + "/", Typeflag: tar.TypeDir, Mode: 0o755, ModTime: stamp}); err != nil {
			return err
		}
		entries[dir] = tar.TypeDir
	}
	return nil
}

func patchDesktop(data []byte) []byte {
	lines := strings.Split(string(data), "\n")
	hasMime := false
	for i, line := range lines {
		if strings.HasPrefix(line, "MimeType=") {
			hasMime = true
		}
		if strings.HasPrefix(line, "Exec=") && !strings.Contains(line, "%") {
			lines[i] += " %U"
		}
	}
	result := strings.Join(lines, "\n")
	if !hasMime {
		result = strings.TrimSuffix(result, "\n") + "\nMimeType=text/markdown;text/x-markdown;text/csv;text/tab-separated-values;text/plain;\n"
	}
	return []byte(result)
}
