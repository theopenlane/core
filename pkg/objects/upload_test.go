package objects

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"os"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/99designs/gqlgen/graphql"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/v2/pkg/objects/mocks"
	"github.com/theopenlane/core/v2/pkg/objects/storage"
)

func TestExtractUploads(t *testing.T) {
	tests := []struct {
		name     string
		input    any
		expected int
	}{
		{
			name: "single upload",
			input: graphql.Upload{
				Filename: "test.txt",
				Size:     100,
			},
			expected: 1,
		},
		{
			name: "slice of uploads",
			input: []graphql.Upload{
				{Filename: "file1.txt", Size: 100},
				{Filename: "file2.txt", Size: 200},
			},
			expected: 2,
		},
		{
			name: "slice of any with uploads",
			input: []any{
				graphql.Upload{Filename: "file1.txt", Size: 100},
				graphql.Upload{Filename: "file2.txt", Size: 200},
				"not an upload",
			},
			expected: 2,
		},
		{
			name: "map with uploads",
			input: map[string]any{
				"file1": graphql.Upload{Filename: "file1.txt", Size: 100},
				"file2": graphql.Upload{Filename: "file2.txt", Size: 200},
			},
			expected: 2,
		},
		{
			name:     "empty slice",
			input:    []graphql.Upload{},
			expected: 0,
		},
		{
			name:     "nil value",
			input:    nil,
			expected: 0,
		},
		{
			name:     "unsupported type",
			input:    "string",
			expected: 0,
		},
		{
			name:     "nested map",
			input:    map[string]any{"nested": map[string]any{"file": graphql.Upload{Filename: "nested.txt", Size: 100}}},
			expected: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := extractUploads(tt.input)
			assert.Check(t, is.Len(result, tt.expected))
		})
	}
}

func TestParseVariablesMap(t *testing.T) {
	tests := []struct {
		name      string
		variables map[string]any
		keys      []string
		wantFiles int
		wantKeys  []string
	}{
		{
			name: "single file upload",
			variables: map[string]any{
				"file": graphql.Upload{
					Filename:    "test.txt",
					Size:        100,
					ContentType: "text/plain",
					File:        strings.NewReader("test content"),
				},
			},
			keys:      nil,
			wantFiles: 1,
			wantKeys:  []string{"file"},
		},
		{
			name: "multiple file uploads",
			variables: map[string]any{
				"file1": graphql.Upload{
					Filename:    "test1.txt",
					Size:        100,
					ContentType: "text/plain",
					File:        strings.NewReader("test1"),
				},
				"file2": graphql.Upload{
					Filename:    "test2.txt",
					Size:        200,
					ContentType: "text/plain",
					File:        strings.NewReader("test2"),
				},
			},
			keys:      nil,
			wantFiles: 2,
			wantKeys:  []string{"file1", "file2"},
		},
		{
			name: "filtered keys",
			variables: map[string]any{
				"file1": graphql.Upload{
					Filename:    "test1.txt",
					Size:        100,
					ContentType: "text/plain",
					File:        strings.NewReader("test1"),
				},
				"file2": graphql.Upload{
					Filename:    "test2.txt",
					Size:        200,
					ContentType: "text/plain",
					File:        strings.NewReader("test2"),
				},
			},
			keys:      []string{"file1"},
			wantFiles: 1,
			wantKeys:  []string{"file1"},
		},
		{
			name: "array of uploads",
			variables: map[string]any{
				"files": []graphql.Upload{
					{
						Filename:    "test1.txt",
						Size:        100,
						ContentType: "text/plain",
						File:        strings.NewReader("test1"),
					},
					{
						Filename:    "test2.txt",
						Size:        200,
						ContentType: "text/plain",
						File:        strings.NewReader("test2"),
					},
				},
			},
			keys:      nil,
			wantFiles: 1,
			wantKeys:  []string{"files"},
		},
		{
			name:      "empty variables",
			variables: map[string]any{},
			keys:      nil,
			wantFiles: 0,
			wantKeys:  []string{},
		},
		{
			name: "no matching keys",
			variables: map[string]any{
				"file": graphql.Upload{
					Filename: "test.txt",
					Size:     100,
					File:     strings.NewReader("test"),
				},
			},
			keys:      []string{"otherKey"},
			wantFiles: 0,
			wantKeys:  []string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := parseVariablesMap(tt.variables, tt.keys...)
			assert.NilError(t, err)
			assert.Check(t, is.Len(result, tt.wantFiles))

			for _, key := range tt.wantKeys {
				assert.Check(t, is.Contains(result, key))
			}
		})
	}
}

func createMultipartForm(files map[string][]string) (*multipart.Form, error) {
	form := &multipart.Form{
		File: make(map[string][]*multipart.FileHeader),
	}

	for key, fileNames := range files {
		for _, fileName := range fileNames {
			content := "test content for " + fileName

			body := &bytes.Buffer{}
			writer := multipart.NewWriter(body)

			h := make(textproto.MIMEHeader)
			h.Set("Content-Disposition", `form-data; name="`+key+`"; filename="`+fileName+`"`)
			h.Set("Content-Type", "text/plain")

			part, err := writer.CreatePart(h)
			if err != nil {
				return nil, err
			}

			if _, err := part.Write([]byte(content)); err != nil {
				return nil, err
			}

			writer.Close()

			reader := multipart.NewReader(body, writer.Boundary())
			multipartForm, err := reader.ReadForm(1024 * 1024)
			if err != nil {
				return nil, err
			}

			form.File[key] = append(form.File[key], multipartForm.File[key]...)
		}
	}

	return form, nil
}

func TestParseMultipartForm(t *testing.T) {
	tests := []struct {
		name      string
		files     map[string][]string
		keys      []string
		wantFiles int
	}{
		{
			name: "single file",
			files: map[string][]string{
				"file": {"test.txt"},
			},
			keys:      nil,
			wantFiles: 1,
		},
		{
			name: "multiple files same key",
			files: map[string][]string{
				"files": {"test1.txt", "test2.txt"},
			},
			keys:      nil,
			wantFiles: 1,
		},
		{
			name: "multiple keys",
			files: map[string][]string{
				"file1": {"test1.txt"},
				"file2": {"test2.txt"},
			},
			keys:      nil,
			wantFiles: 2,
		},
		{
			name: "filtered keys",
			files: map[string][]string{
				"file1": {"test1.txt"},
				"file2": {"test2.txt"},
			},
			keys:      []string{"file1"},
			wantFiles: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			form, err := createMultipartForm(tt.files)
			assert.NilError(t, err)

			result, err := parseMultipartForm(form, tt.keys...)
			assert.NilError(t, err)
			assert.Check(t, is.Len(result, tt.wantFiles))
		})
	}
}

func TestParseFilesFromSource(t *testing.T) {
	t.Run("map source", func(t *testing.T) {
		source := map[string]any{
			"file": graphql.Upload{
				Filename:    "test.txt",
				Size:        100,
				ContentType: "text/plain",
				File:        strings.NewReader("test"),
			},
		}

		result, err := ParseFilesFromSource(source)
		assert.NilError(t, err)
		assert.Check(t, is.Len(result, 1))
	})

	t.Run("http request with nil multipart form", func(t *testing.T) {
		req := &http.Request{}

		result, err := ParseFilesFromSource(req)
		assert.NilError(t, err)
		assert.Check(t, is.Len(result, 0))
	})

	t.Run("http request with multipart form", func(t *testing.T) {
		form, err := createMultipartForm(map[string][]string{
			"file": {"test.txt"},
		})
		assert.NilError(t, err)

		req := &http.Request{
			MultipartForm: form,
		}

		result, err := ParseFilesFromSource(req)
		assert.NilError(t, err)
		assert.Check(t, is.Len(result, 1))
	})

	t.Run("multipart form source", func(t *testing.T) {
		form, err := createMultipartForm(map[string][]string{
			"file": {"test.txt"},
		})
		assert.NilError(t, err)

		result, err := ParseFilesFromSource(form)
		assert.NilError(t, err)
		assert.Check(t, is.Len(result, 1))
	})
}

func TestWriteFilesToContext(t *testing.T) {
	t.Run("new context", func(t *testing.T) {
		ctx := context.Background()
		files := Files{
			"file1": []File{
				{ID: "1", FieldName: "file1"},
			},
		}

		newCtx := WriteFilesToContext(ctx, files)

		result, err := FilesFromContext(newCtx)
		assert.NilError(t, err)
		assert.Check(t, is.Len(result, 1))
		assert.Check(t, is.Len(result["file1"], 1))
	})

	t.Run("append to existing context", func(t *testing.T) {
		ctx := context.Background()
		files1 := Files{
			"file1": []File{
				{ID: "1", FieldName: "file1"},
			},
		}

		ctx = WriteFilesToContext(ctx, files1)

		files2 := Files{
			"file1": []File{
				{ID: "2", FieldName: "file1"},
			},
		}

		ctx = WriteFilesToContext(ctx, files2)

		result, err := FilesFromContext(ctx)
		assert.NilError(t, err)
		assert.Check(t, is.Len(result["file1"], 2))
	})

	t.Run("multiple keys", func(t *testing.T) {
		ctx := context.Background()
		files := Files{
			"file1": []File{
				{ID: "1", FieldName: "file1"},
			},
			"file2": []File{
				{ID: "2", FieldName: "file2"},
			},
		}

		ctx = WriteFilesToContext(ctx, files)

		result, err := FilesFromContext(ctx)
		assert.NilError(t, err)
		assert.Check(t, is.Len(result, 2))
	})
}

func TestUpdateFileInContextByKey(t *testing.T) {
	t.Run("update existing file", func(t *testing.T) {
		ctx := context.Background()
		files := Files{
			"file1": []File{
				{ID: "1", FieldName: "file1", OriginalName: "old.txt"},
			},
		}

		ctx = WriteFilesToContext(ctx, files)

		updatedFile := File{
			ID:           "1",
			FieldName:    "file1",
			OriginalName: "new.txt",
		}

		ctx = UpdateFileInContextByKey(ctx, "file1", updatedFile)

		result, err := FilesFromContextWithKey(ctx, "file1")
		assert.NilError(t, err)
		assert.Check(t, is.Equal("new.txt", result[0].OriginalName))
	})

	t.Run("file not found", func(t *testing.T) {
		ctx := context.Background()
		files := Files{
			"file1": []File{
				{ID: "1", FieldName: "file1"},
			},
		}

		ctx = WriteFilesToContext(ctx, files)

		updatedFile := File{
			ID:        "999",
			FieldName: "file1",
		}

		ctx = UpdateFileInContextByKey(ctx, "file1", updatedFile)

		result, err := FilesFromContextWithKey(ctx, "file1")
		assert.NilError(t, err)
		assert.Check(t, is.Len(result, 1))
		assert.Check(t, is.Equal("1", result[0].ID))
	})

	t.Run("empty context", func(t *testing.T) {
		ctx := context.Background()

		updatedFile := File{
			ID:        "1",
			FieldName: "file1",
		}

		ctx = UpdateFileInContextByKey(ctx, "file1", updatedFile)

		result, err := FilesFromContextWithKey(ctx, "file1")
		assert.NilError(t, err)
		assert.Check(t, is.Len(result, 0))
	})
}

func TestRemoveFileFromContext(t *testing.T) {
	t.Run("remove single file", func(t *testing.T) {
		ctx := context.Background()
		files := Files{
			"file1": []File{
				{ID: "1", FieldName: "file1"},
			},
		}

		ctx = WriteFilesToContext(ctx, files)

		fileToRemove := File{ID: "1"}
		ctx = RemoveFileFromContext(ctx, fileToRemove)

		result, err := FilesFromContext(ctx)
		assert.NilError(t, err)
		assert.Check(t, is.Len(result, 0))
	})

	t.Run("remove one of multiple files", func(t *testing.T) {
		ctx := context.Background()
		files := Files{
			"file1": []File{
				{ID: "1", FieldName: "file1"},
				{ID: "2", FieldName: "file1"},
			},
		}

		ctx = WriteFilesToContext(ctx, files)

		fileToRemove := File{ID: "1"}
		ctx = RemoveFileFromContext(ctx, fileToRemove)

		result, err := FilesFromContextWithKey(ctx, "file1")
		assert.NilError(t, err)
		assert.Check(t, is.Len(result, 1))
		assert.Check(t, is.Equal("2", result[0].ID))
	})

	t.Run("remove non-existent file", func(t *testing.T) {
		ctx := context.Background()
		files := Files{
			"file1": []File{
				{ID: "1", FieldName: "file1"},
			},
		}

		ctx = WriteFilesToContext(ctx, files)

		fileToRemove := File{ID: "999"}
		ctx = RemoveFileFromContext(ctx, fileToRemove)

		result, err := FilesFromContext(ctx)
		assert.NilError(t, err)
		assert.Check(t, is.Len(result["file1"], 1))
	})

	t.Run("empty context", func(t *testing.T) {
		ctx := context.Background()

		fileToRemove := File{ID: "1"}
		ctx = RemoveFileFromContext(ctx, fileToRemove)

		result, err := FilesFromContext(ctx)
		assert.NilError(t, err)
		assert.Check(t, is.Len(result, 0))
	})
}

func TestFilesFromContext(t *testing.T) {
	t.Run("retrieve files", func(t *testing.T) {
		ctx := context.Background()
		files := Files{
			"file1": []File{
				{ID: "1", FieldName: "file1"},
			},
		}

		ctx = WriteFilesToContext(ctx, files)

		result, err := FilesFromContext(ctx)
		assert.NilError(t, err)
		assert.Check(t, is.Len(result, 1))
	})

	t.Run("empty context", func(t *testing.T) {
		ctx := context.Background()

		_, err := FilesFromContext(ctx)
		assert.Check(t, is.ErrorIs(err, storage.ErrNoFilesUploaded))
	})
}

func TestFilesFromContextWithKey(t *testing.T) {
	t.Run("retrieve files by key", func(t *testing.T) {
		ctx := context.Background()
		files := Files{
			"file1": []File{
				{ID: "1", FieldName: "file1"},
			},
			"file2": []File{
				{ID: "2", FieldName: "file2"},
			},
		}

		ctx = WriteFilesToContext(ctx, files)

		result, err := FilesFromContextWithKey(ctx, "file1")
		assert.NilError(t, err)
		assert.Check(t, is.Len(result, 1))
		assert.Check(t, is.Equal("1", result[0].ID))
	})

	t.Run("key not found", func(t *testing.T) {
		ctx := context.Background()
		files := Files{
			"file1": []File{
				{ID: "1", FieldName: "file1"},
			},
		}

		ctx = WriteFilesToContext(ctx, files)

		result, err := FilesFromContextWithKey(ctx, "nonexistent")
		assert.NilError(t, err)
		assert.Check(t, is.Nil(result))
	})

	t.Run("empty context", func(t *testing.T) {
		ctx := context.Background()

		_, err := FilesFromContextWithKey(ctx, "file1")
		assert.Check(t, is.ErrorIs(err, storage.ErrNoFilesUploaded))
	})
}

func TestGetFileIDsFromContext(t *testing.T) {
	t.Run("retrieve file IDs", func(t *testing.T) {
		ctx := context.Background()
		files := Files{
			"file1": []File{
				{ID: "1", FieldName: "file1"},
				{ID: "2", FieldName: "file1"},
			},
			"file2": []File{
				{ID: "3", FieldName: "file2"},
			},
		}

		ctx = WriteFilesToContext(ctx, files)

		result := GetFileIDsFromContext(ctx)
		assert.Check(t, is.Len(result, 3))
		assert.Check(t, is.Contains(result, "1"))
		assert.Check(t, is.Contains(result, "2"))
		assert.Check(t, is.Contains(result, "3"))
	})

	t.Run("empty context", func(t *testing.T) {
		ctx := context.Background()

		result := GetFileIDsFromContext(ctx)
		assert.Check(t, is.Len(result, 0))
	})
}

func TestProcessFilesForMutation(t *testing.T) {
	t.Run("process files with mutation", func(t *testing.T) {
		ctx := context.Background()
		files := Files{
			"file1": []File{
				{ID: "1", FieldName: "file1"},
			},
		}

		ctx = WriteFilesToContext(ctx, files)

		mockMutation := mocks.NewMockMutation(t)
		mockMutation.EXPECT().Type().Return("TestType")
		mockMutation.EXPECT().ID().Return("mutation-id-123", true)

		newCtx, err := ProcessFilesForMutation(ctx, mockMutation, "file1")
		assert.NilError(t, err)

		result, err := FilesFromContextWithKey(newCtx, "file1")
		assert.NilError(t, err)
		assert.Check(t, is.Equal("mutation-id-123", result[0].Parent.ID))
		assert.Check(t, is.Equal("TestType", result[0].Parent.Type))
	})

	t.Run("process files with parent type override", func(t *testing.T) {
		ctx := context.Background()
		files := Files{
			"file1": []File{
				{ID: "1", FieldName: "file1"},
			},
		}

		ctx = WriteFilesToContext(ctx, files)

		mockMutation := mocks.NewMockMutation(t)
		mockMutation.EXPECT().Type().Return("TestType")
		mockMutation.EXPECT().ID().Return("mutation-id-456", true)

		newCtx, err := ProcessFilesForMutation(ctx, mockMutation, "file1", "OverrideType")
		assert.NilError(t, err)

		result, err := FilesFromContextWithKey(newCtx, "file1")
		assert.NilError(t, err)
		assert.Check(t, is.Equal("mutation-id-456", result[0].Parent.ID))
		assert.Check(t, is.Equal("OverrideType", result[0].Parent.Type))
	})

	t.Run("no files in context", func(t *testing.T) {
		ctx := context.Background()

		mockMutation := mocks.NewMockMutation(t)

		newCtx, err := ProcessFilesForMutation(ctx, mockMutation, "file1")
		assert.NilError(t, err)
		assert.Check(t, is.Equal(ctx, newCtx))
	})

	t.Run("different field name", func(t *testing.T) {
		ctx := context.Background()
		files := Files{
			"file1": []File{
				{ID: "1", FieldName: "file1"},
			},
		}

		ctx = WriteFilesToContext(ctx, files)

		mockMutation := mocks.NewMockMutation(t)

		newCtx, err := ProcessFilesForMutation(ctx, mockMutation, "file2")
		assert.NilError(t, err)

		result, err := FilesFromContextWithKey(newCtx, "file1")
		assert.NilError(t, err)
		assert.Check(t, is.Len(result[0].Parent.ID, 0))
	})
}

func TestReaderToSeeker(t *testing.T) {
	t.Run("nil reader", func(t *testing.T) {
		result, err := ReaderToSeeker(nil)
		assert.NilError(t, err)
		assert.Check(t, is.Nil(result))
	})

	t.Run("already a ReadSeeker", func(t *testing.T) {
		data := []byte("test data")
		reader := bytes.NewReader(data)

		result, err := ReaderToSeeker(reader)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(reader, result))
	})

	t.Run("small reader uses buffering", func(t *testing.T) {
		data := []byte("small test data")
		reader := io.NopCloser(bytes.NewReader(data))

		result, err := ReaderToSeeker(reader)
		assert.NilError(t, err)
		assert.Check(t, result != nil)

		buf := make([]byte, len(data))
		n, err := result.Read(buf)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(len(data), n))
		assert.Check(t, is.DeepEqual(data, buf))
	})

	t.Run("buffered reader is returned as is", func(t *testing.T) {
		data := []byte("test data")
		br := NewBufferedReader(data)

		result, err := ReaderToSeeker(br)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(br, result))
	})

	t.Run("reader at the in-memory limit stays in memory", func(t *testing.T) {
		result, err := ReaderToSeeker(io.NopCloser(patternReader(MaxInMemorySize)))
		assert.NilError(t, err)

		sized, ok := result.(SizedReader)
		assert.Assert(t, ok)
		assert.Check(t, is.Equal(int64(MaxInMemorySize), sized.Size()))
	})

	t.Run("large reader spools to a file with the head and the rest in order", func(t *testing.T) {
		result, err := ReaderToSeeker(io.NopCloser(patternReader(MaxInMemorySize + 1)))
		assert.NilError(t, err)

		spool, ok := result.(*spoolFile)
		assert.Assert(t, ok)

		t.Cleanup(func() { ReleaseSeeker(result) })

		content, err := io.ReadAll(spool)
		assert.NilError(t, err)
		assert.Check(t, bytes.Equal(patternBytes(MaxInMemorySize+1), content), "spool content differs from the input")

		// the uploader seeks to measure and rewind
		end, err := spool.Seek(0, io.SeekEnd)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(int64(MaxInMemorySize+1), end))

		start, err := spool.Seek(0, io.SeekStart)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(int64(0), start))
	})

	t.Run("release removes the spool file", func(t *testing.T) {
		result, err := ReaderToSeeker(io.NopCloser(patternReader(MaxInMemorySize + 1)))
		assert.NilError(t, err)

		spool, ok := result.(*spoolFile)
		assert.Assert(t, ok)

		ReleaseSeeker(result)

		_, err = os.Stat(spool.Name())
		assert.Check(t, os.IsNotExist(err))
	})

	t.Run("release leaves other seekers alone", func(t *testing.T) {
		reader := bytes.NewReader([]byte("test data"))

		ReleaseSeeker(reader)

		_, err := reader.Seek(0, io.SeekStart)
		assert.NilError(t, err)
	})

	t.Run("failing reader reports the read error", func(t *testing.T) {
		_, err := ReaderToSeeker(io.NopCloser(iotest.ErrReader(errors.New("boom"))))
		assert.ErrorIs(t, err, ErrFailedToReadData)
	})
}

func TestReaderToReaderAt(t *testing.T) {
	t.Run("small reader stays in memory with its size", func(t *testing.T) {
		data := []byte("small test data")

		result, size, err := ReaderToReaderAt(io.NopCloser(bytes.NewReader(data)))
		assert.NilError(t, err)
		assert.Check(t, is.Equal(int64(len(data)), size))

		_, ok := result.(*BufferedReader)
		assert.Check(t, ok)

		buf := make([]byte, 4)
		_, err = result.ReadAt(buf, 6)
		assert.NilError(t, err)
		assert.Check(t, is.DeepEqual([]byte("test"), buf))
	})

	t.Run("large reader spools to a file and is rewound", func(t *testing.T) {
		result, size, err := ReaderToReaderAt(io.NopCloser(patternReader(MaxInMemorySize + 1)))
		assert.NilError(t, err)

		t.Cleanup(func() { ReleaseSeeker(result) })

		_, ok := result.(*spoolFile)
		assert.Check(t, ok)
		assert.Check(t, is.Equal(int64(MaxInMemorySize+1), size))

		buf := make([]byte, 3)
		_, err = result.ReadAt(buf, MaxInMemorySize-2)
		assert.NilError(t, err)
		assert.Check(t, is.DeepEqual(patternBytes(MaxInMemorySize + 1)[MaxInMemorySize-2:MaxInMemorySize+1], buf))

		pos, err := result.Seek(0, io.SeekCurrent)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(int64(0), pos))
	})

	t.Run("seeker without random access is rejected", func(t *testing.T) {
		_, _, err := ReaderToReaderAt(readSeekerOnly{bytes.NewReader([]byte("data"))})
		assert.Check(t, is.ErrorIs(err, ErrReaderNotRandomAccess))
	})

	t.Run("nil reader is rejected", func(t *testing.T) {
		_, _, err := ReaderToReaderAt(nil)
		assert.Check(t, is.ErrorIs(err, ErrReaderNotRandomAccess))
	})

	t.Run("failing reader reports the read error", func(t *testing.T) {
		_, _, err := ReaderToReaderAt(io.NopCloser(iotest.ErrReader(errors.New("boom"))))
		assert.Check(t, is.ErrorIs(err, ErrFailedToReadData))
	})
}

type readSeekerOnly struct {
	io.ReadSeeker
}

// patternReader yields n bytes counting 0 to 250 over and over, so a lost or reordered chunk changes the content, not just its length
func patternReader(n int) io.Reader {
	return bytes.NewReader(patternBytes(n))
}

// patternBytes is the content patternReader yields
func patternBytes(n int) []byte {
	const prime = 251

	out := make([]byte, n)
	for i := range out {
		out[i] = byte(i % prime)
	}

	return out
}
