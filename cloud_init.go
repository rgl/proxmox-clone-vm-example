package main

import (
	"bytes"
	"fmt"
	"mime/multipart"
	"net/textproto"

	"go.yaml.in/yaml/v3"
)

type CloudConfig struct {
	Users      []User      `yaml:"users,omitempty"`
	WriteFiles []WriteFile `yaml:"write_files,omitempty"`
	RunCmd     []string    `yaml:"runcmd,omitempty"`
}

// see https://docs.cloud-init.io/en/latest/reference/modules.html#users-and-groups
type User struct {
	Name string `yaml:"name"`
}

// WriteFile represents a file to be written by cloud-init
// see https://docs.cloud-init.io/en/latest/reference/modules.html#write-files
type WriteFile struct {
	Path        string `yaml:"path"`
	Content     string `yaml:"content"`
	Owner       string `yaml:"owner,omitempty"`
	Permissions string `yaml:"permissions,omitempty"`
	Encoding    string `yaml:"encoding,omitempty"`
	Append      bool   `yaml:"append,omitempty"`
}

type CloudInitPart struct {
	ContentType string
	Filename    string
	Content     string
}

func NewCloudInit(parts ...CloudInitPart) (string, error) {
	var buf bytes.Buffer

	w := multipart.NewWriter(&buf)

	_, err := fmt.Fprintf(&buf, "Content-Type: multipart/mixed; boundary=\"%s\"\r\nMIME-Version: 1.0\r\n\r\n", w.Boundary())
	if err != nil {
		return "", fmt.Errorf("failed to write mime header: %v", err)
	}

	for i, part := range parts {
		header := make(textproto.MIMEHeader)
		header.Set("Content-Type", part.ContentType)

		if part.Filename != "" {
			header.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, part.Filename))
		}

		partWriter, err := w.CreatePart(header)
		if err != nil {
			return "", fmt.Errorf("failed to create part %d: %v", i, err)
		}

		if _, err := partWriter.Write([]byte(part.Content)); err != nil {
			return "", fmt.Errorf("failed to write part %d content: %v", i, err)
		}
	}

	if err := w.Close(); err != nil {
		return "", fmt.Errorf("failed to close multipart writer: %v", err)
	}

	return buf.String(), nil
}

func NewCloudConfig(cloudConfig CloudConfig) (string, error) {
	d, err := yaml.Marshal(cloudConfig)
	if err != nil {
		return "", fmt.Errorf("failed to marshal cloud-config: %w", err)
	}
	return "#cloud-config\n" + string(d), nil
}

func NewCloudConfigPart(content string) CloudInitPart {
	return CloudInitPart{
		ContentType: "text/cloud-config",
		Content:     content,
	}
}

func NewShellScriptPart(filename, content string) CloudInitPart {
	return CloudInitPart{
		ContentType: "text/x-shellscript",
		Filename:    filename,
		Content:     content,
	}
}
