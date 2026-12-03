package tracker

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/go-sql-driver/mysql"
)

const historyChunkSize = 512 * 1024
const historyMaxSize = 256 * 1024 * 1024

type historyEnvelope struct {
	Encoding string `json:"encoding"`
	Chunks   int    `json:"chunks,omitempty"`
	SHA256   string `json:"sha256,omitempty"`
	Data     []byte `json:"data,omitempty"`
}

func encodeHistory(b []byte) ([][]byte, error) {
	if len(b) > historyMaxSize {
		return nil, errors.New("job history exceeds storage safety limit")
	}
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	if _, e := w.Write(b); e != nil {
		return nil, e
	}
	if e := w.Close(); e != nil {
		return nil, e
	}
	compressed := buf.Bytes()
	sum := sha256.Sum256(compressed)
	count := (len(compressed) + historyChunkSize - 1) / historyChunkSize
	manifest, e := json.Marshal(historyEnvelope{Encoding: "gzip-chunks-v1", Chunks: count, SHA256: hex.EncodeToString(sum[:])})
	if e != nil {
		return nil, e
	}
	rows := [][]byte{manifest}
	for start := 0; start < len(compressed); start += historyChunkSize {
		end := start + historyChunkSize
		if end > len(compressed) {
			end = len(compressed)
		}
		chunk, e := json.Marshal(historyEnvelope{Encoding: "gzip-chunk-v1", Data: compressed[start:end]})
		if e != nil {
			return nil, e
		}
		rows = append(rows, chunk)
	}
	return rows, nil
}

func decodeHistory(rows [][]byte) ([]byte, error) {
	invalid := errors.New("persistent job history is incomplete or corrupt")
	if len(rows) == 0 {
		return nil, invalid
	}
	var manifest historyEnvelope
	if json.Unmarshal(rows[0], &manifest) != nil {
		return nil, invalid
	}
	if manifest.Encoding == "" {
		if len(rows) != 1 {
			return nil, invalid
		}
		return rows[0], nil
	}
	if manifest.Encoding != "gzip-chunks-v1" || manifest.Chunks < 1 || manifest.Chunks > 1024 || len(rows) != manifest.Chunks+1 {
		return nil, invalid
	}
	var compressed bytes.Buffer
	for _, b := range rows[1:] {
		var chunk historyEnvelope
		if json.Unmarshal(b, &chunk) != nil || chunk.Encoding != "gzip-chunk-v1" || len(chunk.Data) > historyChunkSize {
			return nil, invalid
		}
		compressed.Write(chunk.Data)
	}
	sum := sha256.Sum256(compressed.Bytes())
	if hex.EncodeToString(sum[:]) != manifest.SHA256 {
		return nil, invalid
	}
	r, e := gzip.NewReader(&compressed)
	if e != nil {
		return nil, invalid
	}
	defer r.Close()
	b, e := io.ReadAll(io.LimitReader(r, historyMaxSize+1))
	if e != nil || len(b) > historyMaxSize {
		return nil, invalid
	}
	return b, nil
}

func (s *Store) loadDatabase(ctx context.Context) ([]byte, error) {
	tx, e := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	var first []byte
	if e = tx.QueryRowContext(ctx, "SELECT payload FROM tracker_state WHERE id=1").Scan(&first); e != nil {
		return nil, e
	}
	var manifest historyEnvelope
	if e = json.Unmarshal(first, &manifest); e != nil {
		return nil, e
	}
	rows := [][]byte{first}
	if manifest.Encoding != "" {
		if manifest.Chunks < 1 || manifest.Chunks > 1024 {
			return nil, errors.New("invalid history chunk count")
		}
		result, e := tx.QueryContext(ctx, "SELECT id,payload FROM tracker_state WHERE id>=2 AND id<=? ORDER BY id", manifest.Chunks+1)
		if e != nil {
			return nil, e
		}
		for result.Next() {
			var id int
			var b []byte
			if e = result.Scan(&id, &b); e != nil {
				result.Close()
				return nil, e
			}
			if id != len(rows)+1 {
				result.Close()
				return nil, errors.New("missing history chunk")
			}
			rows = append(rows, b)
		}
		e = result.Err()
		result.Close()
		if e != nil {
			return nil, e
		}
	}
	b, e := decodeHistory(rows)
	if e != nil {
		return nil, e
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	return b, nil
}

func storageFailure(e error) error {
	var dbErr *mysql.MySQLError
	if errors.As(e, &dbErr) {
		return fmt.Errorf("could not save TiDB job history (database error code %d)", dbErr.Number)
	}
	return errors.New("could not save TiDB job history")
}

func (s *Store) saveDatabase(ctx context.Context, b []byte) error {
	rows, e := encodeHistory(b)
	if e != nil {
		return e
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return storageFailure(e)
	}
	defer tx.Rollback()
	// Replace chunks and publish their manifest atomically, preserving legacy history on failure.
	for i := 1; i < len(rows); i++ {
		if _, e = tx.ExecContext(ctx, "INSERT INTO tracker_state(id,payload) VALUES(?,?) ON DUPLICATE KEY UPDATE payload=VALUES(payload)", i+1, string(rows[i])); e != nil {
			return storageFailure(e)
		}
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO tracker_state(id,payload) VALUES(1,?) ON DUPLICATE KEY UPDATE payload=VALUES(payload)", string(rows[0])); e != nil {
		return storageFailure(e)
	}
	if _, e = tx.ExecContext(ctx, "DELETE FROM tracker_state WHERE id>?", len(rows)); e != nil {
		return storageFailure(e)
	}
	if e = tx.Commit(); e != nil {
		return storageFailure(e)
	}
	return nil
}
