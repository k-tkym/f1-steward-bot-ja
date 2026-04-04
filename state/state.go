package state

import (
	"encoding/json"
	"os"
	"sync"
)

type State struct {
	ProcessedURLs map[string]bool `json:"processed_urls"`
	mu            sync.Mutex
}

func LoadState(filename string) (*State, error) {
	s := &State{
		ProcessedURLs: make(map[string]bool),
	}

	data, err := os.ReadFile(filename)
	if err != nil {
		if os.IsNotExist(err) {
			return s, nil
		}
		return nil, err
	}

	if err := json.Unmarshal(data, &s.ProcessedURLs); err != nil {
		return nil, err
	}

	return s, nil
}

func (s *State) IsProcessed(url string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ProcessedURLs[url]
}

func (s *State) MarkProcessed(url string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ProcessedURLs[url] = true
}

func (s *State) Save(filename string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := json.MarshalIndent(s.ProcessedURLs, "", "  ")
	if err != nil {
		return err
	}

	return os.WriteFile(filename, data, 0644)
}
