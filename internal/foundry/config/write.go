package config

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"gopkg.in/yaml.v3"
)

// WriteSetting changes one user-file key. A nil value removes the key.
// A sibling lock serializes CLI writers; the file is replaced atomically.
func WriteSetting(path, key string, value *string) error {
	if err := ValidateSetting(key, value); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	resolved, err := writablePath(path)
	if err != nil {
		return err
	}
	path = resolved
	lock, err := os.OpenFile(path+".lock", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // The user selects the local configuration path.
	if errors.Is(err, fs.ErrExist) {
		return fault.New(4, "configuration is locked: "+path+".lock")
	}
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close(); _ = os.Remove(lock.Name()) }()
	data, mode, err := readForWrite(path)
	if err != nil {
		return err
	}
	if _, err = Parse(path, data); err != nil {
		return err
	}
	if value != nil {
		literal := settingLiteral(key, *value)
		value = &literal
	}
	updated, err := editSetting(data, key, value)
	if err != nil {
		return err
	}
	if bytes.Equal(data, updated) {
		return nil
	}
	if _, err = Parse(path, updated); err != nil {
		return err
	}
	return replaceSettings(path, updated, mode)
}

func writablePath(path string) (string, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err == nil {
		return resolved, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	info, statErr := os.Lstat(path)
	if statErr == nil && info.Mode()&os.ModeSymlink != 0 {
		return "", fault.New(2, "configuration symlink target does not exist")
	}
	if statErr != nil && !errors.Is(statErr, fs.ErrNotExist) {
		return "", statErr
	}
	return path, nil
}

func readForWrite(path string) ([]byte, fs.FileMode, error) {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0o600, nil
	}
	if err != nil {
		return nil, 0, err
	}
	if !info.Mode().IsRegular() {
		return nil, 0, fault.New(2, "configuration must be a regular file")
	}
	data, err := os.ReadFile(path) //nolint:gosec // The user selects the local configuration path.
	return data, info.Mode().Perm(), err
}

func replaceSettings(path string, data []byte, mode fs.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".config-*.tmp")
	if err != nil {
		return err
	}
	defer func() { _ = f.Close(); _ = os.Remove(f.Name()) }()
	if _, err = f.Write(data); err != nil {
		return err
	}
	if err = f.Chmod(mode); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return replaceFile(f.Name(), path)
}

func editSetting(data []byte, key string, value *string) ([]byte, error) {
	var document yaml.Node
	if err := yaml.Unmarshal(data, &document); err != nil {
		return nil, err
	}
	if len(document.Content) == 0 {
		document = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}}}
	}
	node := document.Content[0]
	if node.Kind != yaml.MappingNode {
		return nil, fault.New(2, "configuration must be a YAML mapping")
	}
	parts := append([]string{"foundry"}, strings.Split(key, ".")...)
	for _, part := range parts[:len(parts)-1] {
		child := mappingValue(node, part)
		if child == nil {
			if value == nil {
				return data, nil
			}
			child = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			node.Content = append(node.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: part}, child)
		}
		if child.Kind != yaml.MappingNode {
			return nil, fault.New(2, "configuration section must be a YAML mapping")
		}
		node = child
	}
	return editMapping(&document, node, parts[len(parts)-1], value, data)
}

func editMapping(document, node *yaml.Node, name string, value *string, data []byte) ([]byte, error) {
	for i := 0; i < len(node.Content); i += 2 {
		if node.Content[i].Value != name {
			continue
		}
		if value == nil {
			node.Content = append(node.Content[:i], node.Content[i+2:]...)
		} else {
			var scalar yaml.Node
			if err := yaml.Unmarshal([]byte(*value), &scalar); err != nil {
				return nil, err
			}
			old := node.Content[i+1]
			replacement := scalar.Content[0]
			replacement.HeadComment, replacement.LineComment, replacement.FootComment = old.HeadComment, old.LineComment, old.FootComment
			node.Content[i+1] = replacement
		}
		return yaml.Marshal(document)
	}
	if value == nil {
		return data, nil
	}
	var scalar yaml.Node
	if err := yaml.Unmarshal([]byte(*value), &scalar); err != nil {
		return nil, err
	}
	node.Content = append(node.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: name}, scalar.Content[0])
	return yaml.Marshal(document)
}

func mappingValue(node *yaml.Node, key string) *yaml.Node {
	for i := 0; i < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return node.Content[i+1]
		}
	}
	return nil
}
