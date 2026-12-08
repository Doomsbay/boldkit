// Taxdump creation ported from TaxonKit create-taxdump (v0.20.0) so that TaxIDs
// stay identical: Shen W, Ren H (2021) TaxonKit: a practical and efficient NCBI
// taxonomy toolkit. J Genet Genomics 48(9):844-850, doi:10.1016/j.jgg.2021.03.006.
// The ported logic is covered by TaxonKit's license:
//
// The MIT License (MIT)
//
// Copyright © 2016-2021 Wei Shen
//
// Permission is hereby granted, free of charge, to any person obtaining a copy
// of this software and associated documentation files (the "Software"), to deal
// in the Software without restriction, including without limitation the rights
// to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
// copies of the Software, and to permit persons to whom the Software is
// furnished to do so, subject to the following conditions:
//
// The above copyright notice and this permission notice shall be included in
// all copies or substantial portions of the Software.
//
// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
// IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
// FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
// AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
// LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
// OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN
// THE SOFTWARE.

package taxonomy

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/cespare/xxhash/v2"

	boldio "github.com/Doomsbay/BoldKit/internal/io"
	"github.com/Doomsbay/BoldKit/internal/util"
)

const taxdumpAccessionField = 10

var taxdumpNulls = map[string]struct{}{"None": {}, "NULL": {}, "NA": {}}

type taxdumpTree struct {
	rankNames []string
	parent    map[uint32]uint32
	rank      map[uint32]uint8
	name      map[uint32]string
	key       map[uint32]string
	prev      int
}

type taxdumpRows struct {
	leaf    []uint32
	accHash []uint64
}

// CreateTaxdump builds nodes.dmp, names.dmp and taxid.map from a taxonomy TSV
// whose header names nine ranks followed by the processid.
func CreateTaxdump(inputPath, outDir string) error {
	tree, rows, err := buildTaxdumpTree(inputPath)
	if err != nil {
		return err
	}
	dups := duplicateHashes(rows.accHash)
	var multi map[string]*accessionTaxids
	if len(dups) > 0 {
		if multi, err = collectRepeatedAccessions(inputPath, rows, dups); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return fmt.Errorf("create taxdump dir: %w", err)
	}
	mapPath := filepath.Join(outDir, "taxid.map")
	if err := os.Remove(mapPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove old taxid.map: %w", err)
	}
	taxids := tree.sortedTaxids()
	writers := []struct {
		name  string
		write func(io.Writer) error
	}{
		{"nodes.dmp", func(w io.Writer) error { return tree.writeNodes(w, taxids) }},
		{"names.dmp", func(w io.Writer) error { return tree.writeNames(w, taxids) }},
		{"merged.dmp", func(io.Writer) error { return nil }},
		{"delnodes.dmp", func(io.Writer) error { return nil }},
		{"taxid.map", func(w io.Writer) error { return writeTaxidMap(w, inputPath, rows, dups, multi) }},
	}
	for _, f := range writers {
		if err := writeAtomic(filepath.Join(outDir, f.name), f.write); err != nil {
			return err
		}
	}
	util.Logf("taxdump: %d nodes, %d mapped records -> %s", len(taxids)+1, len(rows.leaf)-countZero(rows.leaf), outDir)
	return nil
}

func buildTaxdumpTree(inputPath string) (*taxdumpTree, *taxdumpRows, error) {
	tree := &taxdumpTree{
		parent: make(map[uint32]uint32, 1<<16),
		rank:   make(map[uint32]uint8, 1<<16),
		name:   make(map[uint32]string, 1<<16),
		key:    make(map[uint32]string, 1<<16),
	}
	rows := &taxdumpRows{}
	var ids []uint32
	err := scanTaxdumpInput(inputPath, func(header []string) error {
		for _, v := range header[:taxdumpAccessionField-1] {
			tree.rankNames = append(tree.rankNames, strings.ToLower(v))
		}
		ids = make([]uint32, len(tree.rankNames))
		return nil
	}, func(_ int, items []string) error {
		rows.leaf = append(rows.leaf, tree.add(items[:taxdumpAccessionField-1], ids))
		rows.accHash = append(rows.accHash, xxhash.Sum64String(items[taxdumpAccessionField-1]))
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return tree, rows, nil
}

func (t *taxdumpTree) add(names []string, ids []uint32) uint32 {
	for j, name := range names {
		ids[j] = 0
		if _, null := taxdumpNulls[name]; !null {
			ids[j] = uint32(xxhash.Sum64String(t.rankNames[j]+strings.ToLower(name)) & 0x7fffffff)
		}
	}
	var leaf uint32
	first := true
	for i := len(ids) - 1; i >= 0; i-- {
		taxid := ids[i]
		if taxid == 1 {
			taxid = 2
		}
		if taxid == 0 || names[i] == "" {
			continue
		}
		key := t.rankNames[i] + names[i]
		for {
			reassign := false
			if old, ok := t.key[taxid]; ok {
				if old != key {
					reassign = true
				} else if i > 0 {
					j := i - 1
					for ; j >= 0; j-- {
						if names[j] != "" && ids[j] != 0 {
							break
						}
					}
					if j >= 0 && t.parent[taxid] != ids[j] && t.key[t.parent[taxid]] != t.rankNames[j]+names[j] {
						reassign = true
					}
				}
			} else {
				t.key[taxid] = key
				t.name[taxid] = names[i]
			}
			if _, ok := t.rank[taxid]; !ok {
				t.rank[taxid] = uint8(i)
			}
			if !reassign {
				break
			}
			taxid++
			ids[i] = taxid
		}
		if first {
			leaf = taxid
			t.prev = i
			first = false
			continue
		}
		t.parent[ids[t.prev]] = taxid
		t.prev = i
	}
	t.parent[ids[t.prev]] = 1
	return leaf
}

func (t *taxdumpTree) sortedTaxids() []uint32 {
	taxids := make([]uint32, 0, len(t.key))
	for id := range t.key {
		taxids = append(taxids, id)
	}
	slices.Sort(taxids)
	return taxids
}

func (t *taxdumpTree) writeNodes(w io.Writer, taxids []uint32) error {
	if _, err := fmt.Fprintf(w, "1\t|\t1\t|\tno rank\t|\t\t|\t8\t|\t0\t|\t1\t|\t0\t|\t0\t|\t0\t|\t0\t|\t0\t|\t\t|\n"); err != nil {
		return err
	}
	for _, id := range taxids {
		if _, err := fmt.Fprintf(w, "%d\t|\t%d\t|\t%s\t|\tXX\t|\t0\t|\t1\t|\t11\t|\t1\t|\t0\t|\t1\t|\t1\t|\t0\t|\t\t|\n", id, t.parent[id], t.rankNames[t.rank[id]]); err != nil {
			return err
		}
	}
	return nil
}

func (t *taxdumpTree) writeNames(w io.Writer, taxids []uint32) error {
	if _, err := io.WriteString(w, "1\t|\troot\t|\t\t|\tscientific name\t|\n"); err != nil {
		return err
	}
	for _, id := range taxids {
		if _, err := fmt.Fprintf(w, "%d\t|\t%s\t|\t\t|\tscientific name\t|\n", id, t.name[id]); err != nil {
			return err
		}
	}
	return nil
}

type accessionTaxids struct {
	last   int
	taxids []uint32
}

func duplicateHashes(hashes []uint64) map[uint64]struct{} {
	sorted := slices.Clone(hashes)
	slices.Sort(sorted)
	dups := make(map[uint64]struct{})
	for i := 1; i < len(sorted); i++ {
		if sorted[i] == sorted[i-1] {
			dups[sorted[i]] = struct{}{}
		}
	}
	return dups
}

func collectRepeatedAccessions(inputPath string, rows *taxdumpRows, dups map[uint64]struct{}) (map[string]*accessionTaxids, error) {
	multi := make(map[string]*accessionTaxids)
	err := scanTaxdumpInput(inputPath, nil, func(r int, items []string) error {
		if _, ok := dups[rows.accHash[r]]; !ok || rows.leaf[r] == 0 {
			return nil
		}
		acc := items[taxdumpAccessionField-1]
		entry := multi[acc]
		if entry == nil {
			entry = &accessionTaxids{}
			multi[acc] = entry
		}
		entry.last = r
		if !slices.Contains(entry.taxids, rows.leaf[r]) {
			entry.taxids = append(entry.taxids, rows.leaf[r])
		}
		return nil
	})
	return multi, err
}

func writeTaxidMap(w io.Writer, inputPath string, rows *taxdumpRows, dups map[uint64]struct{}, multi map[string]*accessionTaxids) error {
	var line []byte
	return scanTaxdumpInput(inputPath, nil, func(r int, items []string) error {
		if rows.leaf[r] == 0 {
			return nil
		}
		acc := items[taxdumpAccessionField-1]
		line = append(line[:0], acc...)
		line = append(line, '\t')
		if _, ok := dups[rows.accHash[r]]; !ok {
			line = strconv.AppendUint(line, uint64(rows.leaf[r]), 10)
		} else {
			entry := multi[acc]
			if entry.last != r {
				return nil
			}
			slices.Sort(entry.taxids)
			for i, id := range entry.taxids {
				if i > 0 {
					line = append(line, ',')
				}
				line = strconv.AppendUint(line, uint64(id), 10)
			}
		}
		line = append(line, '\n')
		_, err := w.Write(line)
		return err
	})
}

func scanTaxdumpInput(path string, onHeader func([]string) error, onRow func(int, []string) error) error {
	in, err := boldio.OpenInput(path)
	if err != nil {
		return fmt.Errorf("open taxonomy input: %w", err)
	}
	defer func() { _ = in.Close() }()
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 0, 1<<20), 64<<20)
	numFields := 0
	lineNum := 0
	r := 0
	for scanner.Scan() {
		lineNum++
		line := strings.Trim(scanner.Text(), "\r\n")
		if line == "" {
			continue
		}
		items := strings.Split(line, "\t")
		if numFields == 0 {
			numFields = len(items)
			if numFields != taxdumpAccessionField {
				return fmt.Errorf("taxonomy input %s: header has %d columns, want %d ranks and the processid last", path, numFields, taxdumpAccessionField-1)
			}
			if onHeader != nil {
				if err := onHeader(items); err != nil {
					return err
				}
			}
			continue
		}
		if len(items) != numFields {
			return fmt.Errorf("taxonomy input %s line %d: %d columns, header has %d", path, lineNum, len(items), numFields)
		}
		if err := onRow(r, items); err != nil {
			return err
		}
		r++
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read taxonomy input: %w", err)
	}
	if numFields == 0 {
		return errors.New("taxonomy input is empty")
	}
	return nil
}

func writeAtomic(path string, write func(io.Writer) error) error {
	out, err := boldio.CreateAtomic(path)
	if err != nil {
		return fmt.Errorf("create %s: %w", filepath.Base(path), err)
	}
	buf := bufio.NewWriterSize(out, 1<<20)
	if err := write(buf); err != nil {
		out.Abort()
		return fmt.Errorf("write %s: %w", filepath.Base(path), err)
	}
	if err := buf.Flush(); err != nil {
		out.Abort()
		return fmt.Errorf("flush %s: %w", filepath.Base(path), err)
	}
	if err := out.Commit(); err != nil {
		return fmt.Errorf("commit %s: %w", filepath.Base(path), err)
	}
	return nil
}

func countZero(v []uint32) int {
	n := 0
	for _, x := range v {
		if x == 0 {
			n++
		}
	}
	return n
}
