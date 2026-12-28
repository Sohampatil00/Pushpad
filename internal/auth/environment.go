package auth

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"
)

var envName = regexp.MustCompile("^[A-Za-z_][A-Za-z0-9_]{0,127}$")

func (s *Service) SealEnvironment(project string, env map[string]string) ([]byte, error) {
	if len(env) == 0 {
		return nil, nil
	}
	if s == nil || len(s.key) == 0 {
		return nil, errors.New("configure ENCRYPTION_KEY before saving secrets")
	}
	for k, v := range env {
		if !envName.MatchString(k) || k == "PORT" || strings.ContainsAny(v, "\x00\r\n") {
			return nil, errors.New("invalid variable name, reserved PORT or multiline value")
		}
	}
	data, _ := json.Marshal(env)
	if len(data) > 32768 {
		return nil, errors.New("environment exceeds 32 KiB")
	}
	return s.encrypt(project + "\n" + string(data))
}
func (s *Service) OpenEnvironment(project string, data []byte) (map[string]string, error) {
	if len(data) == 0 {
		return nil, nil
	}
	if s == nil || len(s.key) == 0 {
		return nil, errors.New("encryption key required")
	}
	plain, err := s.decrypt(data)
	prefix := project + "\n"
	if err != nil || !strings.HasPrefix(plain, prefix) {
		return nil, errors.New("cannot decrypt project environment")
	}
	var env map[string]string
	err = json.Unmarshal([]byte(strings.TrimPrefix(plain, prefix)), &env)
	return env, err
}
