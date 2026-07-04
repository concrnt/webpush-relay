package config

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"

	"github.com/go-yaml/yaml"
)

type Config struct {
	Server Server `yaml:"server"`
	APNs   APNs   `yaml:"apns"`
	FCM    FCM    `yaml:"fcm"`
}

type Server struct {
	ListenAddr string `yaml:"listenAddr"`
	LogLevel   string `yaml:"logLevel"`
}

type APNs struct {
	KeyPath   string `yaml:"keyPath"`
	KeyBase64 string `yaml:"keyBase64"`
	KeyID     string `yaml:"keyID"`
	TeamID    string `yaml:"teamID"`
	Topic     string `yaml:"topic"`
}

func (a APNs) Enabled() bool {
	return (a.KeyPath != "" || a.KeyBase64 != "") && a.KeyID != "" && a.TeamID != "" && a.Topic != ""
}

type FCM struct {
	CredentialsPath   string `yaml:"credentialsPath"`
	CredentialsBase64 string `yaml:"credentialsBase64"`
	DryRun            bool   `yaml:"dryRun"`
}

func (f FCM) Enabled() bool {
	return f.CredentialsPath != "" || f.CredentialsBase64 != ""
}

func DeepMerge(dst, src any) error {
	dstPtr := reflect.ValueOf(dst)
	srcPtr := reflect.ValueOf(src)

	if dstPtr.Kind() != reflect.Pointer || srcPtr.Kind() != reflect.Pointer {
		return fmt.Errorf("both arguments must be pointers")
	}

	dstElem := dstPtr.Elem()
	srcElem := srcPtr.Elem()
	if dstElem.Kind() != reflect.Struct || srcElem.Kind() != reflect.Struct {
		return fmt.Errorf("both arguments must be pointers to structs")
	}

	dstType := dstElem.Type()
	for i := range dstElem.NumField() {
		dstField := dstElem.Field(i)
		srcField := srcElem.Field(i)
		structField := dstType.Field(i)

		if !dstField.CanSet() {
			continue
		}

		if isZeroValue(srcField) {
			continue
		}

		switch dstField.Kind() {
		case reflect.Struct:
			if err := DeepMerge(dstField.Addr().Interface(), srcField.Addr().Interface()); err != nil {
				return fmt.Errorf("error merging field %s: %w", structField.Name, err)
			}
		default:
			dstField.Set(srcField)
		}
	}

	return nil
}

func isZeroValue(v reflect.Value) bool {
	return reflect.DeepEqual(v.Interface(), reflect.Zero(v.Type()).Interface())
}

func Load(path string) (Config, error) {

	info, err := os.Stat(path)
	if err != nil {
		return Config{}, err
	}

	config := Default()

	if info.IsDir() {
		files, err := os.ReadDir(path)
		if err != nil {
			slog.Error("Failed to read config directory", "path", path, "error", err)
			return Config{}, err
		}

		for _, file := range files {
			if file.IsDir() {
				continue
			}

			entryPath := filepath.Join(path, file.Name())
			slog.Debug("Loading config from file", "path", entryPath)

			f, err := os.Open(entryPath)
			if err != nil {
				slog.Warn("Failed to open config file, skipping", "path", entryPath, "error", err)
				continue
			}
			defer f.Close()

			var tmp Config
			err = yaml.NewDecoder(f).Decode(&tmp)
			if err != nil {
				slog.Warn("Failed to decode config file, skipping", "path", entryPath, "error", err)
				continue
			}

			err = DeepMerge(&config, &tmp)
			if err != nil {
				slog.Warn("Failed to merge config file, skipping", "path", entryPath, "error", err)
				continue
			}
		}
	} else {
		file, err := os.Open(path)
		if err != nil {
			return Config{}, err
		}
		defer file.Close()

		slog.Debug("Loading config from file", "path", path)

		var loaded Config
		err = yaml.NewDecoder(file).Decode(&loaded)
		if err != nil {
			return Config{}, err
		}

		if err := DeepMerge(&config, &loaded); err != nil {
			return Config{}, err
		}

		return config, nil
	}

	return config, nil
}

func Default() Config {
	return Config{
		Server: Server{
			ListenAddr: ":8000",
			LogLevel:   "info",
		},
	}
}
