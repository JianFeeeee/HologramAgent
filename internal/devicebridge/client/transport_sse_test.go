package client

import "testing"

func TestSSEStreamUsesSharedCoreParser(t *testing.T) {
	s, err := NewSSEStream()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Begin(); err != nil {
		t.Fatal(err)
	}
	// BOM + CRLF + 多行 data + 分块喂入。
	chunk1 := "\xEF\xBB\xBFid: 42\r\nevent: content_delta\r\ndata: {\"type\":\r\n"
	chunk2 := "data: \"content_delta\"}\r\n\r\n"
	evs, err := s.Feed([]byte(chunk1))
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 0 {
		t.Fatalf("premature events: %+v", evs)
	}
	evs, err = s.Feed([]byte(chunk2))
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 1 {
		t.Fatalf("want 1 event, got %+v", evs)
	}
	if evs[0].ID != "42" || evs[0].Event != "content_delta" || evs[0].Data != "{\"type\":\n\"content_delta\"}" {
		t.Fatalf("event = %+v", evs[0])
	}
}
