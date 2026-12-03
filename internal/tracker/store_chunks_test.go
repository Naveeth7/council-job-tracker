package tracker

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"github.com/go-sql-driver/mysql"
	"strings"
	"testing"
)

func TestHistoryChunksLargeRoundTrip(t *testing.T) {
	raw := make([]byte, 8*1024*1024)
	if _, e := rand.Read(raw); e != nil {
		t.Fatal(e)
	}
	b, _ := json.Marshal(map[string]string{"history": base64.StdEncoding.EncodeToString(raw)})
	rows, e := encodeHistory(b)
	if e != nil {
		t.Fatal(e)
	}
	if len(rows) < 3 {
		t.Fatal("expected multiple chunks")
	}
	for _, row := range rows {
		if len(row) > 1024*1024 {
			t.Fatal("database entry too large")
		}
	}
	got, e := decodeHistory(rows)
	if e != nil || !bytes.Equal(got, b) {
		t.Fatalf("round trip: %v", e)
	}
	if _, e = decodeHistory(rows[:len(rows)-1]); e == nil {
		t.Fatal("accepted missing chunk")
	}
	corrupt := append([][]byte(nil), rows...)
	corrupt[1] = []byte(`{"encoding":"gzip-chunk-v1","data":"YQ=="}`)
	if _, e = decodeHistory(corrupt); e == nil {
		t.Fatal("accepted corrupt chunk")
	}
}
func TestHistoryLegacyAndEmpty(t *testing.T) {
	b := []byte(`{"jobs":{},"notified":{}}`)
	got, e := decodeHistory([][]byte{b})
	if e != nil || !bytes.Equal(got, b) {
		t.Fatal("legacy history lost")
	}
	rows, e := encodeHistory(b)
	if e != nil {
		t.Fatal(e)
	}
	got, e = decodeHistory(rows)
	if e != nil || !bytes.Equal(got, b) {
		t.Fatal("empty history round trip")
	}
	if _, e = decodeHistory([][]byte{[]byte(`{"encoding":"unknown"}`)}); e == nil {
		t.Fatal("accepted unknown encoding")
	}
}
func TestStorageDiagnosticDoesNotExposeDatabaseMessage(t *testing.T) {
	e := storageFailure(&mysql.MySQLError{Number: 8004, Message: "secret-password private-host"})
	if strings.Contains(e.Error(), "secret") || strings.Contains(e.Error(), "private") || !strings.Contains(e.Error(), "8004") {
		t.Fatal(e)
	}
}
