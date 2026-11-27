package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
)

// Config is read from a JSON settings file (CONFIG_FILE, default "config.json").
// Every field is optional: missing fields keep their defaults, and the environment
// variables ADDR, DATA_FILE and USERS_FILE override the file (handy for Docker).
type Config struct {
	Addr      string `json:"addr"`
	DataFile  string `json:"dataFile"`
	UsersFile string `json:"usersFile"`
	// Origins allowed to call the API from another site. Empty = same-origin only,
	// which is all the bundled frontend needs (nginx proxies /api).
	AllowedOrigins []string `json:"allowedOrigins"`
	// City for pizzerias from before cities existed, and the first city new visitors see.
	DefaultCity string `json:"defaultCity"`
	// Names of people who may rename, merge and delete pizzerias and remove any photo or rating.
	Admins []string   `json:"admins"`
	Auth   AuthConfig `json:"auth"`
}

type AuthConfig struct {
	PinMinLength    int `json:"pinMinLength"`
	PinMaxLength    int `json:"pinMaxLength"`
	MaxFailedLogins int `json:"maxFailedLogins"`
	LockoutSeconds  int `json:"lockoutSeconds"`
}

func defaultConfig() Config {
	return Config{
		Addr:           ":8080",
		DataFile:       "data/data.json",
		UsersFile:      "data/users.json",
		AllowedOrigins: []string{},
		DefaultCity:    "Ulm",
		Admins:         []string{},
		Auth: AuthConfig{
			PinMinLength:    4,
			PinMaxLength:    8,
			MaxFailedLogins: 5,
			LockoutSeconds:  30,
		},
	}
}

// LoadConfig returns the defaults overlaid with the settings file (if it exists)
// and then with environment variables. Unknown keys in the file are an error, so a
// typo like "pinMinLenght" fails loudly instead of being silently ignored.
func LoadConfig(path string) (Config, error) {
	cfg := defaultConfig()

	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		// no settings file: defaults
	case err != nil:
		return cfg, fmt.Errorf("read %s: %w", path, err)
	default:
		dec := json.NewDecoder(strings.NewReader(string(data)))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&cfg); err != nil {
			return cfg, fmt.Errorf("parse %s: %w", path, err)
		}
	}

	for env, field := range map[string]*string{"ADDR": &cfg.Addr, "DATA_FILE": &cfg.DataFile, "USERS_FILE": &cfg.UsersFile} {
		if v := os.Getenv(env); v != "" {
			*field = v
		}
	}
	if cfg.AllowedOrigins == nil {
		cfg.AllowedOrigins = []string{}
	}
	if cfg.Admins == nil {
		cfg.Admins = []string{}
	}
	return cfg, cfg.validate()
}

func (c Config) validate() error {
	a := c.Auth
	switch {
	case c.Addr == "":
		return errors.New("config: addr must not be empty")
	case c.DataFile == "" || c.UsersFile == "":
		return errors.New("config: dataFile and usersFile must not be empty")
	case strings.TrimSpace(c.DefaultCity) == "":
		return errors.New("config: defaultCity must not be empty")
	case c.DataFile == c.UsersFile:
		return errors.New("config: dataFile and usersFile must be different files")
	case a.PinMinLength < 4:
		return errors.New("config: auth.pinMinLength must be at least 4")
	case a.PinMaxLength < a.PinMinLength || a.PinMaxLength > 32:
		return errors.New("config: auth.pinMaxLength must be between pinMinLength and 32")
	case a.MaxFailedLogins < 1:
		return errors.New("config: auth.maxFailedLogins must be at least 1")
	case a.LockoutSeconds < 1:
		return errors.New("config: auth.lockoutSeconds must be at least 1")
	}
	return nil
}
