package io

import (
	"context"
	"fmt"
	"os"

	"github.com/apache/arrow/go/v18/arrow"
	"github.com/apache/arrow/go/v18/arrow/array"
	"github.com/apache/arrow/go/v18/arrow/memory"
	"github.com/apache/arrow/go/v18/parquet"
	"github.com/apache/arrow/go/v18/parquet/file"
	"github.com/apache/arrow/go/v18/parquet/pqarrow"
)

func parseParquet(path string, opts Options, onRow func(Row) error) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open parquet %s: %w", path, err)
	}
	defer func() { _ = f.Close() }()

	mem := memory.NewGoAllocator()
	pf, err := file.NewParquetReader(parquet.ReaderAtSeeker(f), file.WithReadProps(parquet.NewReaderProperties(mem)))
	if err != nil {
		return fmt.Errorf("open parquet file: %w", err)
	}
	defer func() { _ = pf.Close() }()

	fr, err := pqarrow.NewFileReader(pf, pqarrow.ArrowReadProperties{}, mem)
	if err != nil {
		return fmt.Errorf("create arrow file reader: %w", err)
	}
	arrowSchema, err := fr.Schema()
	if err != nil {
		return fmt.Errorf("read arrow schema: %w", err)
	}
	fields := arrowSchema.Fields()
	header := make([][]byte, len(fields))
	for i, field := range fields {
		header[i] = []byte(field.Name)
	}
	if err := onRow(Row{Line: 0, Fields: header}); err != nil {
		return err
	}

	leaves := make([]int, pf.MetaData().Schema.NumColumns())
	for i := range leaves {
		leaves[i] = i
	}

	ctx := context.Background()
	lineNum := int64(0)
	for rgIdx := 0; rgIdx < pf.NumRowGroups(); rgIdx++ {
		tbl, err := fr.ReadRowGroups(ctx, leaves, []int{rgIdx})
		if err != nil {
			return fmt.Errorf("read row group %d: %w", rgIdx, err)
		}
		err = emitTableRows(tbl, len(header), opts, &lineNum, onRow)
		tbl.Release()
		if err != nil {
			return err
		}
	}

	return nil
}

func emitTableRows(tbl arrow.Table, numCols int, opts Options, lineNum *int64, onRow func(Row) error) error {
	tr := array.NewTableReader(tbl, 0)
	defer tr.Release()
	for tr.Next() {
		rec := tr.Record()
		cols := rec.Columns()
		for r := 0; r < int(rec.NumRows()); r++ {
			*lineNum++
			fields := make([][]byte, numCols)
			for c := 0; c < len(cols) && c < numCols; c++ {
				fields[c] = columnStringValue(cols[c], r)
			}
			if opts.Progress != nil {
				opts.Progress.Increment()
			}
			if err := onRow(Row{Line: *lineNum, Fields: fields}); err != nil {
				return err
			}
		}
	}
	return tr.Err()
}

func columnStringValue(col arrow.Array, row int) []byte {
	if col.IsNull(row) {
		return nil
	}
	switch c := col.(type) {
	case *array.String:
		return []byte(c.Value(row))
	case *array.Binary:
		return c.Value(row)
	case *array.Int64:
		return []byte(fmt.Sprintf("%d", c.Value(row)))
	case *array.Float64:
		return []byte(fmt.Sprintf("%g", c.Value(row)))
	default:
		return []byte(col.ValueStr(row))
	}
}

func parquetRowCount(path string) (int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer func() { _ = f.Close() }()

	pf, err := file.NewParquetReader(parquet.ReaderAtSeeker(f))
	if err != nil {
		return 0, fmt.Errorf("open parquet file: %w", err)
	}
	defer func() { _ = pf.Close() }()

	return pf.NumRows(), nil
}
