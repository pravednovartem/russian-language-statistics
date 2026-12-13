package main

import (
	"encoding/csv"
	"errors"
	"flag"
	"fmt"
	"io"
	"math/rand"
	"os"
	"strconv"
	"time"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	const usage = "Команды: build, summary, query, export, generate, windows. У каждой команды есть -h."
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		_, err := fmt.Fprintln(out, usage)
		return err
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	indexPath := flags.String("index", "frequencies.markov", "путь к индексу частот")
	var corpusPath, prefix, start string
	var order, length int
	var seed int64
	switch args[0] {
	case "build":
		flags.StringVar(&corpusPath, "corpus", "corpus.csv", "CSV с колонкой text")
	case "query":
		flags.StringVar(&prefix, "prefix", "", "префикс длиной 0–13 символов")
	case "export":
		flags.IntVar(&order, "order", 0, "длина префикса, от 0 до 13")
	case "generate":
		flags.StringVar(&start, "text", "", "начало текста на русском языке")
		flags.IntVar(&length, "length", 250, "число добавляемых символов")
		flags.IntVar(&order, "order", maxOrder, "максимальная длина контекста")
		flags.Int64Var(&seed, "seed", time.Now().UnixNano(), "начальное состояние генератора")
	case "summary", "windows":
	default:
		return fmt.Errorf("неизвестная команда %q. %s", args[0], usage)
	}
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("неожиданный аргумент %q", flags.Arg(0))
	}
	if args[0] == "build" {
		if err := buildIndex(corpusPath, *indexPath); err != nil {
			return err
		}
	}
	index, err := openIndex(*indexPath)
	if err != nil {
		return err
	}
	defer index.file.Close()
	switch args[0] {
	case "generate":
		if order < 0 || order > maxOrder || length < 0 {
			return fmt.Errorf("порядок должен быть от 0 до %d, длина не может быть отрицательной", maxOrder)
		}
		generated, err := index.continueText(start, length, order, rand.New(rand.NewSource(seed)))
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, generated)
		return err
	case "windows":
		return index.exportWindows(out)
	case "query":
		context, err := parsePrefix(prefix)
		if err != nil {
			return err
		}
		counts, err := index.distribution(context)
		if err != nil {
			return err
		}
		writer := probabilityWriter(out)
		writeDistribution(writer, fromCodes(context), counts, true)
		writer.Flush()
		return writer.Error()
	case "export":
		if order < 0 || order > maxOrder {
			return fmt.Errorf("длина префикса должна быть от 0 до %d", maxOrder)
		}
		return index.export(out, order)
	default:
		out := csv.NewWriter(out)
		_ = out.Write([]string{"order", "observations"})
		for order, count := range index.header.Totals {
			_ = out.Write([]string{strconv.Itoa(order), strconv.FormatUint(count, 10)})
		}
		out.Flush()
		return out.Error()
	}
}

func probabilityWriter(out io.Writer) *csv.Writer {
	w := csv.NewWriter(out)
	_ = w.Write([]string{"prefix", "symbol", "count", "prefix_count", "probability"})
	return w
}

func writeDistribution(w *csv.Writer, prefix string, counts [radix]uint64, includeZero bool) {
	var total uint64
	for _, count := range counts {
		total += count
	}
	denominator := strconv.FormatUint(total, 10)
	for id := 1; id < radix; id++ {
		count := counts[id]
		if count == 0 && !includeZero {
			continue
		}
		probability := ""
		if total > 0 {
			probability = strconv.FormatFloat(float64(count)/float64(total), 'g', 16, 64)
		}
		_ = w.Write([]string{prefix, characters[id-1], strconv.FormatUint(count, 10), denominator, probability})
	}
}
