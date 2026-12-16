package main

import (
	"encoding/json"
	"errors"
	"os"
	"testing"
)

func TestDefaultUpdateSource(t *testing.T) {
	for _, saved := range []string{"{}", `{"UpdateURL":""}`, `{"UpdateURL":"  "}`} {
		var account Account
		if err := json.Unmarshal([]byte(saved), &account); err != nil {
			t.Fatal(err)
		}
		source, err := resolveUpdateSource(account, nil)
		if err != nil || source != defaultUpdateURL {
			t.Fatalf("default not selected for %s", saved)
		}
	}
	source, err := resolveUpdateSource(Account{}, os.ErrNotExist)
	if err != nil || source != defaultUpdateURL {
		t.Fatal("an unconfigured OSS account must not block public updates")
	}
}

func TestCustomUpdateSource(t *testing.T) {
	custom := "https://downloads.example.org/oss-updates/"
	source, err := resolveUpdateSource(Account{UpdateURL: custom}, nil)
	if err != nil || source != custom {
		t.Fatal("custom update source was replaced")
	}
	if _, err = resolveUpdateSource(Account{UpdateURL: "http://downloads.example.org/"}, nil); err == nil {
		t.Fatal("insecure custom address accepted")
	}
	unreadable := errors.New("account file cannot be decrypted")
	if _, err = resolveUpdateSource(Account{}, unreadable); !errors.Is(err, unreadable) {
		t.Fatal("account read error was hidden")
	}
}
