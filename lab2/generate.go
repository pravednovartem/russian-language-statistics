package main

import (
	"errors"
	"math/rand"
	"strings"
)

func (index *frequencyIndex) continueText(start string, length, order int, random *rand.Rand) (string, error) {
	context := normalize(start, true)
	if len(context) == 0 {
		return "", errors.New("введите начало текста с символами из алфавита корпуса")
	}
	if len(context) > order {
		context = context[len(context)-order:]
	}

	var result strings.Builder
	result.WriteString(start)
	for i := 0; i < length; i++ {
		symbol, err := index.nextSymbol(context, random)
		if err != nil {
			return "", err
		}
		result.WriteString(characters[symbol-1])
		if order > 0 {
			context = append(context, symbol)
			if len(context) > order {
				context = context[1:]
			}
		}
	}
	return result.String(), nil
}

func (index *frequencyIndex) nextSymbol(context []uint8, random *rand.Rand) (uint8, error) {
	// Try the longest available suffix first. The empty suffix is the order-0 distribution.
	for offset := 0; offset <= len(context); offset++ {
		counts, err := index.distribution(context[offset:])
		if err != nil {
			return 0, err
		}
		var total int64
		for _, count := range counts {
			total += int64(count)
		}
		if total == 0 {
			continue
		}
		// Sampling integer weights count gives exactly count / total.
		ticket := random.Int63n(total)
		for symbol, count := range counts {
			ticket -= int64(count)
			if ticket < 0 {
				return uint8(symbol), nil
			}
		}
	}
	return 0, errors.New("в индексе нет частот для генерации")
}
