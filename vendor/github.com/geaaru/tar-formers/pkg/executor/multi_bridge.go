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
package executor

import (
	"archive/tar"
	"errors"
	"fmt"
	"io"

	specs "github.com/geaaru/tar-formers/pkg/specs"
)

// BridgeInput describes a tar stream that the bridge opens and closes.
type BridgeInput struct {
	Spec *specs.SpecFile
	Open func() (io.ReadCloser, error)
}

// RunTaskBridgeMulti processes inputs in order and writes one tar stream.
// Each input is opened in turn and read through EOF before it is closed.
// The first entry that passes the filters for each output path is kept.
func (t *TarFormers) RunTaskBridgeMulti(inputs []BridgeInput,
	out *specs.SpecFile) error {

	if out == nil || out.Writer == nil || t.writer == nil {
		return fmt.Errorf("invalid output task or writer")
	}

	if err := out.Prepare(); err != nil {
		return err
	}
	t.TaskWriter = out
	t.summary = nil
	tarWriter := tar.NewWriter(t.writer)
	seen := make(map[string]bool)

	for i, input := range inputs {
		if input.Spec == nil || input.Open == nil {
			return fmt.Errorf("invalid bridge input %d", i+1)
		}
		t.Task = input.Spec
		if err := t.Task.Prepare(); err != nil {
			return fmt.Errorf("prepare bridge input %d: %w", i+1, err)
		}
		if t.Task.Summary && t.summary == nil {
			t.summary = specs.NewTaskSummary()
		}

		reader, err := input.Open()
		if err != nil {
			return fmt.Errorf("open bridge input %d: %w", i+1, err)
		}
		err = t.handleTarBridgeFlow(tar.NewReader(reader), tarWriter, seen)
		if err == nil {
			// A tar can end before the underlying stream reaches EOF.
			_, err = io.Copy(io.Discard, reader)
		}
		if err := errors.Join(err, reader.Close()); err != nil {
			return fmt.Errorf("process bridge input %d: %w", i+1, err)
		}
	}

	return tarWriter.Close()
}
