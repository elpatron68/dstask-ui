package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// AddFirstUser saves a user in config.yaml, which must exist and not contain
// any users. Comments and other settings stay.
func AddFirstUser(username, passwordHash string) error {
	dir, err := DataDir()
	if err != nil {
		return err
	}
	return addFirstUser(filepath.Join(dir, "config.yaml"), username, passwordHash)
}

func addFirstUser(path, username, passwordHash string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return err
	}
	if doc.Kind == 0 { // empty, or only comments
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode}}, HeadComment: doc.HeadComment}
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return fmt.Errorf("%s does not contain settings", path)
	}
	var users yaml.Node
	if err := users.Encode([]UserConfig{{Username: username, PasswordHash: passwordHash}}); err != nil {
		return err
	}
	found := false
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == "users" {
			old := root.Content[i+1]
			if len(old.Content) > 0 || old.Kind == yaml.AliasNode {
				return errors.New("config.yaml already contains users")
			}
			users.HeadComment, users.LineComment, users.FootComment = old.HeadComment, old.LineComment, old.FootComment
			root.Content[i+1] = &users
			found = true
		}
	}
	if !found {
		root.Content = append(root.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: "users"}, &users)
	}
	out, err := yaml.Marshal(&doc)
	if err != nil {
		return err
	}
	// Never write a file that the app could not read any more
	var check Config
	if err := yaml.Unmarshal(out, &check); err != nil || len(check.Users) != 1 || check.Users[0].PasswordHash != passwordHash {
		return fmt.Errorf("the user could not be added to %s: %v", path, err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".config-*") // only readable by the user
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(out)
	if err := errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
