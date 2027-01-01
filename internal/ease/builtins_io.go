package ease

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

type loadIOError struct {
	err *EaseError
}

func (e *loadIOError) Error() string { return e.err.Error() }
func (e *loadIOError) Unwrap() error { return e.err }

func (ev *Evaluator) readLoadBytes(pathStr string, line, col int) ([]byte, error) {
	if mfs := ev.activeMemFS(); mfs != nil {
		raw, isDir, err := mfs.readFile(pathStr)
		if isDir {
			return nil, &loadIOError{err: newError("RuntimeError", line, col, ev.source, fmt.Sprintf("Cannot load %q: path is a directory", pathStr), "Pass a file path to 'load'.")}
		}
		if err != nil {
			return nil, &loadIOError{err: newError("RuntimeError", line, col, ev.source, fmt.Sprintf("Failed to read file %q: %v", pathStr, err), "Check that the file path exists and is readable.")}
		}
		if len(raw) > maxFileSize {
			return nil, newError("RuntimeError", line, col, ev.source, fmt.Sprintf("File %q exceeds %d MB limit", pathStr, maxFileSize/(1024*1024)), "Keep loaded files within the 50 MB size limit.")
		}
		return raw, nil
	}
	if capErr := ev.policy.CheckPath(CapFSRead, pathStr); capErr != nil {
		return nil, newError("RuntimeError", line, col, ev.source, capErr.Error(), "Pass '--allow-read=<dir>' to permit reading this path.")
	}
	f, err := os.Open(pathStr)
	if err != nil {
		return nil, &loadIOError{err: newError("RuntimeError", line, col, ev.source, fmt.Sprintf("Failed to read file %q: %v", pathStr, err), "Check that the file path exists and is readable.")}
	}
	defer func() { _ = f.Close() }()

	if info, statErr := f.Stat(); statErr == nil {
		if info.IsDir() {
			return nil, &loadIOError{err: newError("RuntimeError", line, col, ev.source, fmt.Sprintf("Cannot load %q: path is a directory", pathStr), "Pass a file path to 'load'.")}
		}
		if info.Size() > maxFileSize {
			return nil, newError("RuntimeError", line, col, ev.source, fmt.Sprintf("File %q exceeds %d MB limit", pathStr, maxFileSize/(1024*1024)), "Keep loaded files within the 50 MB size limit.")
		}
	}

	raw, err := io.ReadAll(io.LimitReader(f, maxFileSize+1))
	if err != nil {
		return nil, &loadIOError{err: newError("RuntimeError", line, col, ev.source, fmt.Sprintf("Failed to read file %q: %v", pathStr, err), "")}
	}
	if len(raw) > maxFileSize {
		return nil, newError("RuntimeError", line, col, ev.source, fmt.Sprintf("File %q exceeds %d MB limit", pathStr, maxFileSize/(1024*1024)), "Keep loaded files within the 50 MB size limit.")
	}
	return raw, nil
}

func (ev *Evaluator) evalLoad(pathStr, mode string, line, col int) (Value, error) {
	if strings.TrimSpace(pathStr) == "" {
		return nil, newError("RuntimeError", line, col, ev.source, "load requires a non-empty file path", "Example: load \"./notes.txt\"")
	}
	raw, err := ev.readLoadBytes(pathStr, line, col)
	if err != nil {
		return nil, err
	}

	if mode == "bytes" {
		out := make([]Value, len(raw))
		for i, b := range raw {
			out[i] = float64(b)
		}
		return NewSequence("number", out...), nil
	}

	if !utf8.Valid(raw) {
		return nil, newError(
			"RuntimeError",
			line,
			col,
			ev.source,
			fmt.Sprintf("File %q contains invalid UTF-8 bytes", pathStr),
			"Use 'load <path> as bytes' for binary files.",
		)
	}
	text := norm.NFC.String(strings.TrimPrefix(string(raw), "\uFEFF"))
	if mode == "text" {
		return text, nil
	}

	if mode == "json" {
		return ev.parseJSONValue(text, line, col)
	}

	// mode == "csv"
	return ev.parseCSVText(text, fmt.Sprintf("CSV file %q", pathStr), line, col)
}

func (ev *Evaluator) parseCSVText(text, sourceLabel string, line, col int) (*SequenceValue, error) {
	if len(text) > maxFileSize {
		return nil, newError("RuntimeError", line, col, ev.source,
			fmt.Sprintf("%s exceeds %d MB limit", sourceLabel, maxFileSize/(1024*1024)),
			"Keep CSV inputs within the 50 MB size limit.")
	}
	reader := csv.NewReader(strings.NewReader(text))
	headerRow, err := reader.Read()
	if errors.Is(err, io.EOF) || len(headerRow) == 0 {
		return nil, newError("RuntimeError", line, col, ev.source, fmt.Sprintf("%s is empty", sourceLabel), "Provide at least a header row in the CSV.")
	}
	if err != nil {
		return nil, newError("RuntimeError", line, col, ev.source, fmt.Sprintf("Invalid CSV in %s: %v", sourceLabel, err), "Check CSV quoting and ensure every row has the same number of columns.")
	}

	headers := make([]string, len(headerRow))
	seenHeaders := make(map[string]bool, len(headerRow))
	for i, h := range headerRow {
		nh := norm.NFC.String(h)
		if seenHeaders[nh] {
			return nil, newError("RuntimeError", line, col, ev.source, fmt.Sprintf("Duplicate CSV header %q in %s", nh, sourceLabel), "Ensure every CSV column header has a unique name.")
		}
		seenHeaders[nh] = true
		headers[i] = nh
	}

	var rows []Value
	for {
		row, rErr := reader.Read()
		if errors.Is(rErr, io.EOF) {
			break
		}
		if rErr != nil {
			return nil, newError("RuntimeError", line, col, ev.source, fmt.Sprintf("Invalid CSV in %s: %v", sourceLabel, rErr), "Check CSV quoting and ensure every row has the same number of columns.")
		}
		if len(rows) >= maxListSize {
			return nil, newError("RuntimeError", line, col, ev.source,
				fmt.Sprintf("%s exceeds maximum of %d rows", sourceLabel, maxListSize),
				fmt.Sprintf("Keep CSV inputs within %d rows.", maxListSize))
		}
		fields := make(map[string]Value, len(headers))
		order := make([]string, len(headers))
		copy(order, headers)
		for i, h := range headers {
			fields[h] = norm.NFC.String(row[i])
		}
		rows = append(rows, &RawMapValue{Fields: fields, Order: order, FromCSV: true})
	}
	return NewSequence("", rows...), nil
}

func (ev *Evaluator) writeFileBytes(pathStr string, data []byte, line, col int) error {
	if mfs := ev.activeMemFS(); mfs != nil {
		if err := mfs.writeFile(pathStr, data, ev.currentNow()); err != nil {
			return newError("RuntimeError", line, col, ev.source, fmt.Sprintf("Failed to save file %q: %v", pathStr, err), "Check that the target directory exists and is not a directory.")
		}
		return nil
	}
	if err := os.WriteFile(pathStr, data, 0o644); err != nil {
		return newError("RuntimeError", line, col, ev.source, fmt.Sprintf("Failed to save file %q: %v", pathStr, err), "Check that the target directory exists and is writable.")
	}
	return nil
}

func (ev *Evaluator) evalSave(pathStr string, data Value, format string, env *Env, line, col int) error {
	if strings.TrimSpace(pathStr) == "" {
		return newError("TypeError", line, col, ev.source, "save requires a non-empty text file path as first argument", "Example: save \"./out.txt\" content")
	}
	if capErr := ev.policy.CheckPath(CapFSWrite, pathStr); capErr != nil {
		return newError("RuntimeError", line, col, ev.source, capErr.Error(), "Pass '--allow-write=<dir>' to permit writing this path.")
	}
	switch format {
	case "", "text":
		str, ok := data.(string)
		if !ok {
			if format == "text" {
				return newError("TypeError", line, col, ev.source, fmt.Sprintf("save ... as text requires text, got %s", TypeName(data)), "Write 'save <path> <data> as json|csv|bytes' for structured data or bytes.")
			}
			return newError(
				"TypeError",
				line,
				col,
				ev.source,
				fmt.Sprintf("Cannot save %s without an explicit format; write 'save <path> <data> as json|csv|bytes'", TypeName(data)),
				"Add 'as json', 'as csv', or 'as bytes' after the data argument.",
			)
		}
		if !utf8.ValidString(str) {
			return newError("RuntimeError", line, col, ev.source, "Text passed to save contains invalid UTF-8 bytes", "")
		}
		if err := ev.writeFileBytes(pathStr, []byte(str), line, col); err != nil {
			return err
		}
		return nil

	case "json":
		if _, isStr := data.(string); isStr {
			return newError(
				"TypeError",
				line,
				col,
				ev.source,
				"Cannot save raw text with 'as json'; pass a record, list, or map instead",
				"To save a text string directly, omit 'as json': save \"./out.txt\" txt",
			)
		}
		jsonText, err := ev.formatJSONValue(data, line, col)
		if err != nil {
			return err
		}
		if err := ev.writeFileBytes(pathStr, []byte(jsonText), line, col); err != nil {
			return err
		}
		return nil

	case "csv":
		csvText, err := ev.formatCSVValue(data, env, line, col)
		if err != nil {
			return err
		}
		if err := ev.writeFileBytes(pathStr, []byte(csvText), line, col); err != nil {
			return err
		}
		return nil

	case "bytes":
		lv, ok := data.(*SequenceValue)
		if !ok {
			return newError("TypeError", line, col, ev.source, fmt.Sprintf("save ... as bytes requires a sequence of byte numbers (0..255), got %s", TypeName(data)), "Example: save \"./out.bin\" byte_seq as bytes")
		}
		buf := make([]byte, lv.Len())
		var byteErr error
		lv.ForEach(func(i int, el Value) bool {
			n, isNum := el.(float64)
			if !isNum || n != math.Trunc(n) || n < 0 || n > 255 {
				byteErr = newError(
					"RuntimeError",
					line,
					col,
					ev.source,
					fmt.Sprintf("Byte value at index %d must be an integer in 0..255, got %s", i+1, FormatValue(el)),
					"Pass a sequence of integer byte values (0..255) to 'save ... as bytes'.",
				)
				return false
			}
			buf[i] = byte(int(n))
			return true
		})
		if byteErr != nil {
			return byteErr
		}
		if err := ev.writeFileBytes(pathStr, buf, line, col); err != nil {
			return err
		}
		return nil

	default:
		return newError("TypeError", line, col, ev.source, fmt.Sprintf("Unsupported format %q for 'save'", format), "Supported formats for 'save' are: text, json, csv, bytes.")
	}
}
