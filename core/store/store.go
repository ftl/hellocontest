package store

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"io"
	"log"
	"os"

	"google.golang.org/protobuf/proto"

	"github.com/ftl/hellocontest/core/model"
)

type latestFormat = v1Format

// NewFileStore returns a new file based Store.
func NewFileStore(filename string, parser model.CallsignParser) *FileStore {
	format := formatFromFile(filename)
	log.Printf("Using %T for %s", format, filename)
	return &FileStore{
		filename: filename,
		format:   format,
		parser:   parser,
	}
}

type FileStore struct {
	filename string
	format   fileFormat
	parser   model.CallsignParser
}

func (f *FileStore) Exists() bool {
	_, err := os.Stat(f.filename)
	if err != nil {
		return !os.IsNotExist(err)
	}
	return true
}

func (f *FileStore) ReadAll() ([]model.QSO, *model.Station, *model.Contest, *model.KeyerSettings, []model.QTC, error) {
	b, err := os.ReadFile(f.filename)
	if err != nil {
		return nil, nil, nil, nil, nil, err
	}

	reader := bytes.NewReader(b)
	bufferedReader := bufio.NewReader(reader)
	pbReader := &pbReadWriter{reader: bufferedReader}
	return f.format.ReadAll(pbReader, f.parser)
}

func (f *FileStore) WriteQSO(qso model.QSO) error {
	file, err := os.OpenFile(f.filename, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	defer file.Close()

	return f.format.WriteQSO(&pbReadWriter{writer: file}, qso)
}

func (f *FileStore) WriteStation(station model.Station) error {
	file, err := os.OpenFile(f.filename, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	defer file.Close()

	return f.format.WriteStation(&pbReadWriter{writer: file}, station)
}

func (f *FileStore) WriteContest(contest model.Contest) error {
	file, err := os.OpenFile(f.filename, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	defer file.Close()

	return f.format.WriteContest(&pbReadWriter{writer: file}, contest)
}

func (f *FileStore) WriteKeyer(keyer model.KeyerSettings) error {
	file, err := os.OpenFile(f.filename, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	defer file.Close()

	return f.format.WriteKeyer(&pbReadWriter{writer: file}, keyer)
}

func (f *FileStore) WriteQTC(qtc model.QTC) error {
	file, err := os.OpenFile(f.filename, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	defer file.Close()

	return f.format.WriteQTC(&pbReadWriter{writer: file}, qtc)
}

func (f *FileStore) Clear() error {
	file, err := os.Create(f.filename)
	if err != nil {
		return err
	}
	defer file.Close()
	f.format = new(latestFormat)
	f.format.Clear(&pbReadWriter{writer: file})
	return file.Sync()
}

type pbReader interface {
	Read(pb proto.Message) error
	ReadPreamble() (int32, error)
}

type pbWriter interface {
	Write(pb proto.Message) error
	WritePreamble() error
}

type pbReadWriter struct {
	reader io.Reader
	writer io.Writer
}

func (rw *pbReadWriter) Read(pb proto.Message) error {
	var length int32
	err := binary.Read(rw.reader, binary.LittleEndian, &length)
	if err != nil {
		return err
	}

	b := make([]byte, length)
	_, err = io.ReadFull(rw.reader, b)
	if err != nil {
		return err
	}

	return proto.Unmarshal(b, pb)
}

func (rw *pbReadWriter) ReadPreamble() (int32, error) {
	var preamble int32
	err := binary.Read(rw.reader, binary.LittleEndian, &preamble)
	if err != nil {
		return 0, err
	}
	return preamble, nil
}

func (rw *pbReadWriter) Write(pb proto.Message) error {
	b, err := proto.Marshal(pb)
	if err != nil {
		return err
	}

	length := int32(len(b))
	err = binary.Write(rw.writer, binary.LittleEndian, length)
	if err != nil {
		return err
	}

	_, err = rw.writer.Write(b)
	if err != nil {
		return err
	}

	return nil
}

func (rw *pbReadWriter) WritePreamble() error {
	preamble := int32(0)
	return binary.Write(rw.writer, binary.LittleEndian, preamble)
}
