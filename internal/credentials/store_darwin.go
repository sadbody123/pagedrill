//go:build darwin

package credentials

import (
	"errors"
	"os/exec"
	"strings"
)

type platformStore struct{}

func (platformStore) Set(name, value string) error {
	return exec.Command("security", "add-generic-password", "-U", "-a", name, "-s", service, "-w", value).Run()
}
func (platformStore) Get(name string) (string, error) {
	output, err := exec.Command("security", "find-generic-password", "-a", name, "-s", service, "-w").Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 44 {
			return "", nil
		}
		return "", err
	}
	return strings.TrimSpace(string(output)), nil
}
func (platformStore) Delete(name string) error {
	err := exec.Command("security", "delete-generic-password", "-a", name, "-s", service).Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 44 {
		return nil
	}
	return err
}
