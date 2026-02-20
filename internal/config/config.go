package config

import (
	"bufio"
	"os"
	"strings"
)

// Config holds the application configuration.
type Config struct {
	URLs []string
}

// Parse reads the config file at the given path.
// Returns an empty Config if the file doesn't exist.
// Lines starting with # are treated as comments.
func Parse(path string) (*Config, error) {
	file, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &Config{URLs: []string{}}, nil
		}
		return nil, err
	}
	defer file.Close()

	var urls []string
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line != "" && !strings.HasPrefix(line, "#") {
			urls = append(urls, line)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return &Config{URLs: urls}, nil
}
