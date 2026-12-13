package main

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode"
)

// Unicode order also matches SQLite's BINARY collation for UTF-8 strings.
const symbols = " !,.?абвгдежзийклмнопрстуфхцчшщъыьэюяё"

var characters = strings.Split(symbols, "")

var alphabet = func() map[rune]uint8 {
	ids := make(map[rune]uint8, len(characters))
	for i, r := range []rune(symbols) {
		ids[r] = uint8(i + 1)
	}
	return ids
}()

func normalize(text string, keepTrailingSpace bool) []uint8 {
	out := make([]uint8, 0, len(text))
	pendingSpace := false
	for _, r := range text {
		if unicode.IsSpace(r) {
			pendingSpace = len(out) > 0
			continue
		}
		id := alphabet[unicode.ToLower(r)]
		if id == 0 {
			continue
		}
		if pendingSpace {
			out = append(out, alphabet[' '])
			pendingSpace = false
		}
		out = append(out, id)
	}
	if pendingSpace && keepTrailingSpace {
		out = append(out, alphabet[' '])
	}
	return out
}

func parsePrefix(text string) ([]uint8, error) {
	var out []uint8
	for _, r := range text {
		id := alphabet[unicode.ToLower(r)]
		if id == 0 {
			return nil, fmt.Errorf("символ %q не входит в алфавит", r)
		}
		out = append(out, id)
	}
	if len(out) > maxOrder {
		return nil, fmt.Errorf("префикс длиннее %d символов", maxOrder)
	}
	return out, nil
}

func fromCodes(codes []uint8) string {
	var text strings.Builder
	for _, id := range codes {
		text.WriteString(characters[id-1])
	}
	return text.String()
}

func readCorpus(path string, consume func([]uint8) error) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()

	reader := csv.NewReader(file)
	fields, err := reader.Read()
	if err != nil {
		return fmt.Errorf("заголовок CSV: %w", err)
	}
	column := -1
	for i, field := range fields {
		if i == 0 {
			field = strings.TrimPrefix(field, "\ufeff")
		}
		if field == "text" {
			column = i
			break
		}
	}
	if column < 0 {
		return errors.New("в CSV нет колонки text")
	}
	reader.ReuseRecord = true
	for row := 2; ; row++ {
		fields, err := reader.Read()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("запись CSV %d: %w", row, err)
		}
		if err := consume(normalize(fields[column], false)); err != nil {
			return err
		}
	}
}
