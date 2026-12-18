package llm

import (
	"strings"
	"testing"
)

func TestRecordTruncates(t *testing.T) {
	big := strings.Repeat("é", CallResultCap)
	reads := script{}
	for range RunResultCap/CallResultCap + 2 {
		reads = append(reads, call("read", nil))
	}
	res, _ := run(t, testAgentReading(0, false, append(reads, report(OutcomeDone)), big))
	first, last := res.Calls[0], res.Calls[len(reads)-1]
	if !first.Truncated || first.ResultSize != len(big) || len(first.Result) > CallResultCap || !strings.HasSuffix(first.Result, "é") {
		t.Fatalf("per call: truncated %v, size %d, kept %d", first.Truncated, first.ResultSize, len(first.Result))
	}
	if !last.Truncated || last.Result != "" || last.ResultSize != len(big) {
		t.Fatalf("past the run's cap: %+v", last)
	}
}

func TestRecordRedacts(t *testing.T) {
	res := &Result{}
	args := map[string]any{"text": "use Bearer abcdefghijklmnopqrstuvwxyz", "api_key": "k-123",
		"nested": map[string]any{"password": "hunter22", "list": []any{"xoxb-1234567890-abcdef"}}, "page_token": "next-42"}
	i := res.startCall("post", "chat", args, true)
	res.endCall(i, callEnd{result: `{"access_token": "ya29.abcdefgh", "ok": true} and sk-ant-0123456789abcdefghij`})
	c := res.Calls[i.n]
	kept := c.Args
	nested := kept["nested"].(map[string]any)
	if kept["api_key"] != Redacted || nested["password"] != Redacted || nested["list"].([]any)[0] != Redacted ||
		strings.Contains(kept["text"].(string), "abcdefghijklmnop") || kept["page_token"] != "next-42" {
		t.Fatalf("args: %+v", kept)
	}
	if strings.Contains(c.Result, "ya29") || strings.Contains(c.Result, "sk-ant") || !strings.Contains(c.Result, `"ok": true`) {
		t.Fatalf("result: %s", c.Result)
	}
	if args["api_key"] != "k-123" || args["nested"].(map[string]any)["password"] != "hunter22" {
		t.Fatalf("the call's own arguments were changed: %+v", args)
	}
}

func TestRecordKeepsTheNewestCalls(t *testing.T) {
	res := &Result{}
	post := res.startCall("post", "chat", nil, true)
	res.endCall(post, callEnd{result: "sent"})
	for range MaxCalls {
		read := res.startCall("read", "", nil, false)
		res.endCall(read, callEnd{result: "page"})
	}
	if len(res.Calls) != MaxCalls || res.CallsNotKept != 1 || len(res.Writes) != 0 || res.ToolCalls != MaxCalls+1 {
		t.Fatalf("kept %d calls (%d not), %d writes", len(res.Calls), res.CallsNotKept, len(res.Writes))
	}
	if missing := res.missingWrites([]string{"post"}); len(missing) != 0 {
		t.Fatalf("a write no longer kept counts as never made: %v", missing)
	}
}
