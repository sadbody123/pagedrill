//go:build linux

package credentials

import (
	"bytes"
	"errors"
	"os/exec"
	"strings"
)

type platformStore struct{}

func (platformStore) Set(name, value string) error {
	command := exec.Command("secret-tool", "store", "--label", service, "service", service, "account", name)
	command.Stdin = strings.NewReader(value)
	return command.Run()
}
func (platformStore) Get(name string) (string, error) {
	output, err := exec.Command("secret-tool", "lookup", "service", service, "account", name).Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			return "", nil
		}
		return "", err
	}
	return strings.TrimSpace(string(output)), nil
}
func (platformStore) Delete(name string) error {
	command := exec.Command("secret-tool", "clear", "service", service, "account", name)
	command.Stdin = bytes.NewReader(nil)
	return command.Run()
}
