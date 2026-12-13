package main

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestIndexMatchesDirectCounts(t *testing.T) {
	dir := t.TempDir()
	corpus := filepath.Join(dir, "corpus.csv")
	indexPath := filepath.Join(dir, "counts.markov")
	data := "\ufeffid,text\n1,\"ЁЖ, ёж!\nВот-дом? А2.\"\n2,АБВГДЕЁЖЗИЙКЛМНО\n3,АБВГДЕЁЖЗИЙКЛМНП\n4,АБВГДЕЁЖЗИЙКЛМНП\n5,а\n"
	if err := os.WriteFile(corpus, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	if err := buildIndex(corpus, indexPath); err != nil {
		t.Fatal(err)
	}
	index, err := openIndex(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	defer index.file.Close()

	text := []rune("ёж, ёж! вотдом? а. абвгдеёжзийклмно абвгдеёжзийклмнп абвгдеёжзийклмнп а")
	for order := 0; order <= maxOrder; order++ {
		t.Run(fmt.Sprint(order), func(t *testing.T) {
			expected := make(map[string][radix]uint64)
			var total uint64
			for i := order; i < len(text); i++ {
				context := string(text[i-order : i])
				counts := expected[context]
				counts[alphabet[text[i]]]++
				expected[context] = counts
				total++
			}
			if got := index.header.Totals[order]; got != total {
				t.Fatalf("total = %d, want %d", got, total)
			}
			for context, want := range expected {
				prefix, _ := parsePrefix(context)
				got, err := index.distribution(prefix)
				if err != nil || got != want {
					t.Fatalf("distribution for %q = %v, %v; want %v", context, got, err, want)
				}
			}
			var output bytes.Buffer
			if err := index.export(&output, order); err != nil {
				t.Fatal(err)
			}
			rows, err := csv.NewReader(&output).ReadAll()
			if err != nil {
				t.Fatal(err)
			}
			seen := make(map[string][radix]uint64)
			seenRows := make(map[[2]string]bool)
			for _, row := range rows[1:] {
				counts, ok := expected[row[0]]
				if !ok {
					t.Fatalf("unexpected context %q", row[0])
				}
				id := alphabet[[]rune(row[1])[0]]
				count, err := strconv.ParseUint(row[2], 10, 64)
				pair := [2]string{row[0], row[1]}
				if err != nil || count != counts[id] || seenRows[pair] {
					t.Fatalf("unexpected transition %v", row)
				}
				seenRows[pair] = true
				distribution := seen[row[0]]
				distribution[id] = count
				seen[row[0]] = distribution
			}
			for prefix, counts := range expected {
				if seen[prefix] != counts {
					t.Fatalf("export for %q = %v, want %v", prefix, seen[prefix], counts)
				}
			}
		})
	}
	var missing bytes.Buffer
	if err := run([]string{"query", "-index", indexPath, "-prefix", "яяяяяяяяяяяяя"}, &missing); err != nil {
		t.Fatal(err)
	}
	if strings.Count(missing.String(), ",0,0,\n") != len(characters) {
		t.Fatal("an unseen prefix must yield an undefined probability for every symbol")
	}
}
