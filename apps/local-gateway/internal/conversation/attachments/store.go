// Package attachments owns private temporary raster images. It never binds a
// workspace or accepts a caller-supplied filesystem path.
package attachments

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"sync"
	"syscall"

	"gateai_aicp/packages/local-conversation-contract/protocol"
)

var ErrUnavailable = errors.New("image unavailable")

type Store struct {
	root      string
	userID    string
	gatewayID string
	mu        sync.Mutex
}

func New(tempDir, userID, gatewayID string) (*Store, error) {
	if userID == "" || gatewayID == "" {
		return nil, ErrUnavailable
	}
	digest := sha256.Sum256([]byte(userID + "\x00" + gatewayID))
	root := filepath.Join(tempDir, "codriver-images-"+hex.EncodeToString(digest[:16]))
	if err := os.Mkdir(root, 0700); err != nil && !os.IsExist(err) {
		return nil, err
	}
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
		return nil, ErrUnavailable
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != uint32(os.Getuid()) {
		return nil, ErrUnavailable
	}
	return &Store{root: root, userID: userID, gatewayID: gatewayID}, nil
}

func inspect(data []byte) (string, error) {
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width <= 0 || config.Height <= 0 || int64(config.Width)*int64(config.Height) > 40_000_000 || (format != "png" && format != "jpeg") {
		return "", ErrUnavailable
	}
	return "image/" + format, nil
}

func (s *Store) Put(reader io.Reader) (protocol.ImageRef, error) {
	data, err := io.ReadAll(io.LimitReader(reader, protocol.MaxImageBytes+1))
	if err != nil || len(data) > protocol.MaxImageBytes {
		return protocol.ImageRef{}, ErrUnavailable
	}
	mime, err := inspect(data)
	if err != nil {
		return protocol.ImageRef{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := os.ReadDir(s.root)
	if err != nil {
		return protocol.ImageRef{}, err
	}
	var size int64
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil {
			return protocol.ImageRef{}, err
		}
		size += info.Size()
	}
	if size+int64(len(data)) > 500*1024*1024 {
		return protocol.ImageRef{}, errors.New("temporary image storage full")
	}
	token := make([]byte, 32)
	if _, err := rand.Read(token); err != nil {
		return protocol.ImageRef{}, err
	}
	id := hex.EncodeToString(token)
	file, err := os.OpenFile(filepath.Join(s.root, id), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return protocol.ImageRef{}, err
	}
	_, writeErr := file.Write(data)
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		_ = os.Remove(filepath.Join(s.root, id))
		return protocol.ImageRef{}, ErrUnavailable
	}
	name := "粘贴图片.png"
	if mime == "image/jpeg" {
		name = "粘贴图片.jpg"
	}
	return protocol.ImageRef{ID: id, GatewayID: s.gatewayID, Name: name, MIMEType: mime, SizeBytes: int64(len(data))}, nil
}

func (s *Store) Read(ref protocol.ImageRef, userID string) ([]byte, error) {
	if s == nil || userID != s.userID || ref.GatewayID != s.gatewayID || ref.Validate() != nil {
		return nil, ErrUnavailable
	}
	path := filepath.Join(s.root, ref.ID)
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, ErrUnavailable
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != ref.SizeBytes {
		return nil, ErrUnavailable
	}
	data, err := io.ReadAll(io.LimitReader(file, protocol.MaxImageBytes+1))
	if err != nil {
		return nil, ErrUnavailable
	}
	mime, err := inspect(data)
	if err != nil || mime != ref.MIMEType {
		return nil, ErrUnavailable
	}
	return data, nil
}

func (s *Store) Resolve(ref protocol.ImageRef, userID string) (string, error) {
	if _, err := s.Read(ref, userID); err != nil {
		return "", err
	}
	return filepath.Join(s.root, ref.ID), nil
}

func (s *Store) UserID() string    { return s.userID }
func (s *Store) GatewayID() string { return s.gatewayID }
