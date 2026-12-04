package tfcode

import (
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"unicode"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/mr-karan/writ/internal/addr"
	"github.com/zclconf/go-cty/cty"
)

// ModuleAddress is the module instance address s, such as
// module.zone["x"] or module.a[0].module.b, in the form OpenTofu writes,
// so that two spellings of one key compare equal. "" is the root module.
// It is false when s is not a module instance address.
func ModuleAddress(s string) (string, bool) {
	if s == "" {
		return "", true
	}
	path, diags := hclsyntax.ParseTraversalAbs([]byte(s), "", hcl.InitialPos)
	if diags.HasErrors() || len(path) < 2 {
		return "", false
	}
	var b strings.Builder
	for i := 0; i < len(path); {
		var step string
		switch t := path[i].(type) {
		case hcl.TraverseRoot:
			step = t.Name
		case hcl.TraverseAttr:
			step = t.Name
		}
		if step != "module" || i+1 >= len(path) {
			return "", false
		}
		name, ok := path[i+1].(hcl.TraverseAttr)
		if !ok || !addr.IsIdent(name.Name) {
			return "", false
		}
		if b.Len() > 0 {
			b.WriteByte('.')
		}
		b.WriteString("module." + name.Name)
		i += 2
		if i < len(path) {
			if idx, ok := path[i].(hcl.TraverseIndex); ok {
				switch k := idx.Key; {
				case k.Type() == cty.String && k.IsKnown() && !k.IsNull():
					b.WriteString("[" + QuoteAddressKey(k.AsString()) + "]")
				case k.Type() == cty.Number && k.IsKnown() && !k.IsNull():
					n, acc := k.AsBigFloat().Int64()
					if acc != big.Exact || n < 0 {
						return "", false
					}
					b.WriteString("[" + strconv.FormatInt(n, 10) + "]")
				default:
					return "", false
				}
				i++
			}
		}
	}
	return b.String(), true
}

// QuoteAddressKey is s quoted as OpenTofu 1.13.9 quotes a string key in an
// address, in toHCLQuotedString of internal/addrs/instance_key.go.
// It is Quoted without the move to NFC, as OpenTofu prints a key.
func QuoteAddressKey(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for i, r := range s {
		switch r {
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '$', '%':
			b.WriteRune(r)
			if strings.HasPrefix(s[i+1:], "{") {
				b.WriteRune(r)
			}
		default:
			switch {
			case unicode.IsPrint(r):
				b.WriteRune(r)
			case r < 0x10000:
				fmt.Fprintf(&b, `\u%04x`, r)
			default:
				fmt.Fprintf(&b, `\U%08x`, r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}
