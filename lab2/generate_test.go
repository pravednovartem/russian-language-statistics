package main

import (
	"math/rand"
	"os"
	"path/filepath"
	"testing"
)

func TestContinueTextUsesCountsAndSuffixes(t *testing.T) {
	dir := t.TempDir()
	corpus := filepath.Join(dir, "corpus.csv")
	path := filepath.Join(dir, "frequencies.markov")
	// After "а" the corpus contains one space and two occurrences of "б".
	if err := os.WriteFile(corpus, []byte("text\nабв абв а г\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := buildIndex(corpus, path); err != nil {
		t.Fatal(err)
	}
	index, err := openIndex(path)
	if err != nil {
		t.Fatal(err)
	}
	defer index.file.Close()

	const start = "ЯЯА"
	random := rand.New(rand.NewSource(22))
	reference := rand.New(rand.NewSource(22))
	for i := 0; i < 30; i++ {
		// The longer contexts are absent and the generator falls back to "а".
		expected := start + "б"
		if reference.Int63n(3) == 0 {
			expected = start + " "
		}
		got, err := index.continueText(start, 1, maxOrder, random)
		if err != nil || got != expected {
			t.Fatalf("got %q (%v), want %q", got, err, expected)
		}
	}

	got, err := index.continueText("А ", 1, maxOrder, random)
	if err != nil || got != "А г" {
		t.Fatalf("trailing space was not used as context: %q (%v)", got, err)
	}
	// The corpus ends with "г", so generating after it falls back to order 0.
	got, err = index.continueText("г", 1, maxOrder, rand.New(rand.NewSource(11)))
	atZero, zeroErr := index.continueText("г", 1, 0, rand.New(rand.NewSource(11)))
	if err != nil || zeroErr != nil || got != atZero || len([]rune(got)) != 2 {
		t.Fatalf("order-0 fallback: got %q (%v), want %q (%v)", got, err, atZero, zeroErr)
	}
}
