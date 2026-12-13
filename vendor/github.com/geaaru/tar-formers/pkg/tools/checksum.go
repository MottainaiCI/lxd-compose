/*
Copyright © 2021-2026 Daniele Rondina <geaaru@macaronios.org>

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU General Public License as published by
the Free Software Foundation, either version 3 of the License, or
(at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
GNU General Public License for more details.

You should have received a copy of the GNU General Public License
along with this program. If not, see <http://www.gnu.org/licenses/>.
*/
package tools

import (
	"crypto/md5"
	"crypto/sha256"
	"crypto/sha512"
	"fmt"
	"hash"

	"golang.org/x/crypto/blake2b"
)

const (
	HashMd5     = "md5"
	HashSha256  = "sha256"
	HashSha512  = "sha512"
	HashBlake2b = "blake2b"
)

type FileHashesWriter struct {
	hashes map[string]hash.Hash
	// Keep the order of the algorithms to write the hashes.
	algos []string
	size  int64
}

// DefaultFileHashes returns the algorithms used by NewFileHashesWriter.
func DefaultFileHashes() []string {
	return []string{HashMd5, HashSha512, HashBlake2b}
}

func newHash(algo string) (hash.Hash, error) {
	switch algo {
	case HashMd5:
		return md5.New(), nil
	case HashSha256:
		return sha256.New(), nil
	case HashSha512:
		return sha512.New(), nil
	case HashBlake2b:
		return blake2b.New512([]byte{})
	default:
		return nil, fmt.Errorf("unsupported hash algorithm %s", algo)
	}
}

// NewFileHashesWriter creates a writer that calculates
// the md5, sha512 and blake2b hashes.
func NewFileHashesWriter() *FileHashesWriter {
	// The default algorithms are always supported.
	ans, _ := NewFileHashesWriterWithHashes(DefaultFileHashes())
	return ans
}

// NewFileHashesWriterWithHashes creates a writer that calculates
// the hashes of the algorithms in input.
func NewFileHashesWriterWithHashes(algos []string) (*FileHashesWriter, error) {
	ans := &FileHashesWriter{
		hashes: make(map[string]hash.Hash, len(algos)),
		algos:  []string{},
		size:   int64(0),
	}

	for _, algo := range algos {
		if _, present := ans.hashes[algo]; present {
			continue
		}
		h, err := newHash(algo)
		if err != nil {
			return nil, err
		}
		ans.hashes[algo] = h
		ans.algos = append(ans.algos, algo)
	}

	return ans, nil
}

func (f *FileHashesWriter) Write(b []byte) (int, error) {
	n := len(b)

	if n > 0 {
		// Increment byte counter
		f.size += int64(n)

		for _, algo := range f.algos {
			if _, err := f.hashes[algo].Write(b); err != nil {
				return n, err
			}
		}
	}

	return n, nil
}

func (f *FileHashesWriter) Size() int64 {
	return f.size
}

// HasHash returns true if the algorithm is calculated.
func (f *FileHashesWriter) HasHash(algo string) bool {
	_, ans := f.hashes[algo]
	return ans
}

// Sum returns the hex sum of the algorithm or an empty string
// if the algorithm is not calculated.
func (f *FileHashesWriter) Sum(algo string) string {
	h, ok := f.hashes[algo]
	if !ok {
		return ""
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

// Checksums returns the hex sum of all the calculated algorithms.
func (f *FileHashesWriter) Checksums() map[string]string {
	ans := make(map[string]string, len(f.algos))
	for _, algo := range f.algos {
		ans[algo] = f.Sum(algo)
	}
	return ans
}

func (f *FileHashesWriter) MD5() string {
	return f.Sum(HashMd5)
}

func (f *FileHashesWriter) Sha256() string {
	return f.Sum(HashSha256)
}

func (f *FileHashesWriter) Sha512() string {
	return f.Sum(HashSha512)
}

func (f *FileHashesWriter) Blake2b() string {
	return f.Sum(HashBlake2b)
}
