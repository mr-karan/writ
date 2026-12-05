package archtest

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strings"
	"testing"
)

// protoSums are the SHA-256 of the plugin protocols, versions 5.10 and
// 6.10, as copied from OpenTofu, and of the Go code `just proto` generates
// from them.
var protoSums = map[string]string{
	"proto/tfplugin5.proto":                   "aa7ec5dabf6eacbf2c56ad4422e3a7af8eb2e9ef9fd992681a456fd6c78a31db",
	"proto/tfplugin6.proto":                   "89009162f545910215b4675ca759c3ba284d02596a008046faf255dd3f8b8e91",
	"internal/tfplugin5/tfplugin5.pb.go":      "964d5aa22d934c0ca37044ef8bd446a2739b144d91bb6a9d01dfc135076021a8",
	"internal/tfplugin5/tfplugin5_grpc.pb.go": "90f9ab8df67d746f60e80381d3d5b15865198838546ee71e81be66ae60443cbe",
	"internal/tfplugin6/tfplugin6.pb.go":      "2a6cfaffc05a6ea97f5fedd088c7fe8334291a6261bb423b7023723c5dc65be8",
	"internal/tfplugin6/tfplugin6_grpc.pb.go": "f508da9c289cbc8426191c75009d338a96acc97c17d15d41f064b1e247c03310",
}

// TestProtocolFilesAreNotEdited fails an edit by hand to a protocol file
// or to the code generated from it. A new protocol version is copied from
// OpenTofu, generated with `just proto`, and recorded in protoSums.
func TestProtocolFilesAreNotEdited(t *testing.T) {
	for file, want := range protoSums {
		b, err := os.ReadFile("../../" + file)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(b)
		got := hex.EncodeToString(sum[:])
		switch {
		case got == want:
		case strings.HasSuffix(file, ".proto"):
			t.Errorf("%s has SHA-256 %s, want %s: it is OpenTofu's file and is not edited here. If you copied a newer version of the protocol from OpenTofu, run `just proto` and set protoSums", file, got, want)
		default:
			t.Errorf("%s has SHA-256 %s, want %s: `just proto` generates it from proto/, and it is not edited. If `just proto` wrote it, set protoSums", file, got, want)
		}
	}
}
