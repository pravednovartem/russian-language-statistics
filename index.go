package main

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
)

const (
	maxOrder   = 13
	radix      = 39 // 38 symbols and zero as end-of-fragment padding.
	tailLength = maxOrder - 1
	groupCount = radix * radix
	recordSize = 12 // uint64 key tail, uint32 cumulative count.
	magic      = "RUMKV002"
	headerSize = int64(len(magic) + 8*(maxOrder+1+groupCount+1))
)

var powers = func() [tailLength + 1]uint64 {
	var out [tailLength + 1]uint64
	out[0] = 1
	for i := 1; i < len(out); i++ {
		out[i] = out[i-1] * radix
	}
	return out
}()

// Keys are ordered by the first two digits (group), then the twelve remaining digits.
type key struct {
	group int
	tail  uint64
}

func (k key) prepend(id uint8) key {
	return key{
		group: int(id)*radix + k.group/radix,
		tail:  uint64(k.group%radix)*powers[tailLength-1] + k.tail/radix,
	}
}

func (k key) digit(position int) uint8 {
	switch position {
	case 0:
		return uint8(k.group / radix)
	case 1:
		return uint8(k.group % radix)
	default:
		return uint8(k.tail / powers[maxOrder-position] % radix)
	}
}

func (k key) prefix(length int) key {
	switch length {
	case 0:
		return key{}
	case 1:
		return key{group: k.group / radix * radix}
	default:
		scale := powers[maxOrder+1-length]
		return key{group: k.group, tail: k.tail / scale * scale}
	}
}

type indexHeader struct {
	Magic   [len(magic)]byte
	Totals  [maxOrder + 1]uint64
	Offsets [groupCount + 1]uint64 // record indices at the start of each group
}

type frequencyIndex struct {
	file   *os.File
	header indexHeader
}

func buildIndex(corpusPath, indexPath string) error {
	if corpusPath == indexPath {
		return errors.New("пути к корпусу и индексу должны отличаться")
	}
	if input, err := os.Stat(corpusPath); err == nil {
		if output, err := os.Stat(indexPath); err == nil && os.SameFile(input, output) {
			return errors.New("пути к корпусу и индексу указывают на один файл")
		}
	}
	header := indexHeader{Magic: [len(magic)]byte([]byte(magic))}
	var groups [groupCount][]uint64
	var stream []uint8
	err := readCorpus(corpusPath, func(text []uint8) error {
		if len(text) == 0 {
			return nil
		}
		if len(stream) > 0 {
			stream = append(stream, alphabet[' '])
		}
		if uint64(len(stream))+uint64(len(text)) > math.MaxUint32 {
			return errors.New("корпус превышает предел формата индекса (2³²−1 символов)")
		}
		stream = append(stream, text...)
		return nil
	})
	if err != nil {
		return err
	}
	if len(stream) == 0 {
		return errors.New("корпус не содержит символов из заданного алфавита")
	}
	for order := 0; order <= maxOrder && order < len(stream); order++ {
		header.Totals[order] = uint64(len(stream) - order)
	}
	var current key
	for i := len(stream) - 1; i >= 0; i-- {
		current = current.prepend(stream[i])
		groups[current.group] = append(groups[current.group], current.tail)
	}

	file, err := os.CreateTemp(filepath.Dir(indexPath), ".markov-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if _, err := file.Seek(headerSize, io.SeekStart); err != nil {
		return err
	}
	writer := bufio.NewWriterSize(file, 256*1024)
	var records uint64
	var cumulative uint32
	var record [recordSize]byte
	for group, tails := range groups {
		header.Offsets[group] = records
		slices.Sort(tails)
		for i := 0; i < len(tails); {
			tail := tails[i]
			end := i + 1
			for end < len(tails) && tails[end] == tail {
				end++
			}
			cumulative += uint32(end - i)
			binary.LittleEndian.PutUint64(record[:8], tail)
			binary.LittleEndian.PutUint32(record[8:], cumulative)
			if _, err := writer.Write(record[:]); err != nil {
				return err
			}
			records++
			i = end
		}
	}
	header.Offsets[groupCount] = records
	if err := writer.Flush(); err != nil {
		return err
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if err := binary.Write(file, binary.LittleEndian, &header); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), indexPath)
}

func openIndex(path string) (*frequencyIndex, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	index := &frequencyIndex{file: file}
	if err := index.readHeader(); err != nil {
		file.Close()
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return index, nil
}

func (index *frequencyIndex) readHeader() error {
	if err := binary.Read(index.file, binary.LittleEndian, &index.header); err != nil {
		return err
	}
	info, err := index.file.Stat()
	if err != nil {
		return err
	}
	header := &index.header
	records := header.Offsets[groupCount]
	valid := string(header.Magic[:]) == magic &&
		header.Offsets[0] == 0 && slices.IsSorted(header.Offsets[:]) &&
		records > 0 && records <= header.Totals[0] && header.Totals[0] <= math.MaxUint32 &&
		info.Size() == headerSize+int64(records)*recordSize
	if !valid {
		return errors.New("повреждённый или неподдерживаемый индекс")
	}
	_, cumulative, err := index.readRecord(records - 1)
	if err == nil && cumulative != header.Totals[0] {
		return errors.New("неверный счётчик символов в индексе")
	}
	return err
}

func (index *frequencyIndex) readRecord(position uint64) (uint64, uint64, error) {
	var raw [recordSize]byte
	_, err := index.file.ReadAt(raw[:], headerSize+int64(position)*recordSize)
	return binary.LittleEndian.Uint64(raw[:8]), uint64(binary.LittleEndian.Uint32(raw[8:])), err
}

// rank returns the number of corpus positions whose stored window precedes bound.
func (index *frequencyIndex) rank(bound key, inclusive bool) (uint64, error) {
	lower, upper := index.header.Offsets[bound.group], index.header.Offsets[bound.group+1]
	for lower < upper {
		middle := lower + (upper-lower)/2
		tail, _, err := index.readRecord(middle)
		if err != nil {
			return 0, err
		}
		if tail < bound.tail || (inclusive && tail == bound.tail) {
			lower = middle + 1
		} else {
			upper = middle
		}
	}
	if lower == 0 {
		return 0, nil
	}
	_, cumulative, err := index.readRecord(lower - 1)
	return cumulative, err
}

func (index *frequencyIndex) distribution(prefix []uint8) ([radix]uint64, error) {
	var counts [radix]uint64
	for symbol := 1; symbol < radix; symbol++ {
		// All windows starting with prefix + symbol lie between these bounds.
		low, high := key{}, key{group: groupCount - 1, tail: powers[tailLength] - 1}
		low, high = low.prepend(uint8(symbol)), high.prepend(uint8(symbol))
		for i := len(prefix) - 1; i >= 0; i-- {
			low, high = low.prepend(prefix[i]), high.prepend(prefix[i])
		}
		start, err := index.rank(low, false)
		if err != nil {
			return counts, err
		}
		end, err := index.rank(high, true)
		if err != nil {
			return counts, err
		}
		counts[symbol] = end - start
	}
	return counts, nil
}

func (index *frequencyIndex) eachWindow(consume func(key, uint64) error) error {
	reader := bufio.NewReaderSize(io.NewSectionReader(index.file, headerSize, int64(index.header.Offsets[groupCount])*recordSize), 256*1024)
	var raw [recordSize]byte
	var previous uint64
	for group := 0; group < groupCount; group++ {
		for i := index.header.Offsets[group]; i < index.header.Offsets[group+1]; i++ {
			if _, err := io.ReadFull(reader, raw[:]); err != nil {
				return err
			}
			window := key{group: group, tail: binary.LittleEndian.Uint64(raw[:8])}
			cumulative := uint64(binary.LittleEndian.Uint32(raw[8:]))
			if cumulative <= previous {
				return errors.New("в индексе нарушен порядок накопленных счётчиков")
			}
			if err := consume(window, cumulative-previous); err != nil {
				return err
			}
			previous = cumulative
		}
	}
	return nil
}

func (index *frequencyIndex) exportWindows(out io.Writer) error {
	writer := bufio.NewWriterSize(out, 256*1024)
	var buffer [64]byte
	err := index.eachWindow(func(window key, count uint64) error {
		line := buffer[:0]
		for i := 0; i <= maxOrder; i++ {
			id := window.digit(i)
			if id == 0 {
				break
			}
			line = append(line, characters[id-1]...)
		}
		line = append(line, '\t')
		line = strconv.AppendUint(line, count, 10)
		line = append(line, '\n')
		_, err := writer.Write(line)
		return err
	})
	if err != nil {
		return err
	}
	return writer.Flush()
}

func (index *frequencyIndex) export(out io.Writer, order int) error {
	writer := probabilityWriter(out)
	var context key
	var counts [radix]uint64
	var total uint64
	flush := func() error {
		codes := make([]uint8, order)
		for i := range codes {
			codes[i] = context.digit(i)
		}
		writeDistribution(writer, fromCodes(codes), counts, order == 0)
		return writer.Error()
	}
	err := index.eachWindow(func(window key, count uint64) error {
		symbol := window.digit(order)
		if symbol == 0 {
			return nil
		}
		prefix := window.prefix(order)
		if prefix != context && total != 0 {
			if err := flush(); err != nil {
				return err
			}
			counts = [radix]uint64{}
		}
		context = prefix
		counts[symbol] += count
		total += count
		return nil
	})
	if err != nil {
		return err
	}
	if total != index.header.Totals[order] {
		return errors.New("итог экспорта не совпадает с числом наблюдений в индексе")
	}
	if total > 0 {
		if err := flush(); err != nil {
			return err
		}
	}
	writer.Flush()
	return writer.Error()
}
