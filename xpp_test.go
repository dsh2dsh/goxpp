package xpp

import (
	"bytes"
	"encoding/xml"
	"io"
	"net/url"
	"os"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func BenchmarkNextTag(b *testing.B) {
	tests := []struct {
		name string
		feed []byte
	}{
		{name: "large_atom.xml"},
		{name: "large_rss.xml"},
	}

	for i := range tests {
		tt := &tests[i]
		data, err := os.ReadFile("testdata/" + tt.name)
		require.NoError(b, err)
		tt.feed = data
	}

	b.ReportAllocs()
	for b.Loop() {
		for _, tt := range tests {
			p := NewXMLPullParser(bytes.NewReader(tt.feed), false, nil)
			for {
				event, err := p.NextTag()
				if err != nil || event == EndDocument {
					break
				}
			}
		}
	}
}

func TestEventName(t *testing.T) {
	eventNameTests := []struct {
		event    XMLEventType
		expected string
	}{
		{StartTag, "StartTag"},
		{EndTag, "EndTag"},
		{StartDocument, "StartDocument"},
		{EndDocument, "EndDocument"},
		{ProcessingInstruction, "ProcessingInstruction"},
		{Directive, "Directive"},
		{Comment, "Comment"},
		{Text, "Text"},
		{IgnorableWhitespace, "IgnorableWhitespace"},
	}

	p := XMLPullParser{}
	for _, test := range eventNameTests {
		actual := p.EventName(test.event)
		assert.Equal(t, test.expected, actual, "Expect event name %s did not match actual event name %s.\n", test.expected, actual)
	}
}

func TestSpaceStackSelfClosingTag(t *testing.T) {
	crReader := func(charset string, input io.Reader) (io.Reader, error) {
		return input, nil
	}
	r := bytes.NewBufferString(`<a:y xmlns:a="z"/><x>foo</x>`)
	p := NewXMLPullParser(r, false, crReader)
	toNextStart(t, p)
	assert.Equal(t, map[string]string{"z": "a"}, p.Spaces)
	toNextStart(t, p)
	assert.Equal(t, map[string]string{}, p.Spaces)
}

func TestSpaceStackNestedTag(t *testing.T) {
	crReader := func(charset string, input io.Reader) (io.Reader, error) {
		return input, nil
	}
	r := bytes.NewBufferString(`<y xmlns:a="z"><a:x>foo</a:x></y><w></w>`)
	p := NewXMLPullParser(r, false, crReader)
	toNextStart(t, p)
	assert.Equal(t, map[string]string{"z": "a"}, p.Spaces)
	toNextStart(t, p)
	assert.Equal(t, map[string]string{"z": "a"}, p.Spaces)
	toNextStart(t, p)
	assert.Equal(t, map[string]string{}, p.Spaces)
}

func TestDecodeElementDepth(t *testing.T) {
	crReader := func(charset string, input io.Reader) (io.Reader, error) {
		return input, nil
	}
	r := bytes.NewBufferString(`<root><d2>foo</d2><d2>bar</d2></root>`)
	p := NewXMLPullParser(r, false, crReader)

	type v struct{}

	// move to root
	p.NextTag()
	assert.Equal(t, "root", p.Name)
	assert.Equal(t, 1, p.Depth)

	// decode first <d2>
	p.NextTag()
	assert.Equal(t, "d2", p.Name)
	assert.Equal(t, 2, p.Depth)
	p.DecodeElement(&v{})

	// decode second <d2>
	p.NextTag()
	assert.Equal(t, "d2", p.Name)
	assert.Equal(t, 2, p.Depth) // should still be 2, not 3
	p.DecodeElement(&v{})
}

func TestDecodeElementNamespaceStack(t *testing.T) {
	crReader := func(charset string, input io.Reader) (io.Reader, error) {
		return input, nil
	}

	// The first <d2> declares its own namespace (b:w). After decoding it, that
	// scope must be popped so the parser is back to root's namespaces.
	r := bytes.NewBufferString(`<root xmlns:a="z"><d2 xmlns:b="w">foo</d2><d2>bar</d2></root>`)
	p := NewXMLPullParser(r, false, crReader)

	p.NextTag() // root
	assert.Equal(t, map[string]string{"z": "a"}, p.Spaces)
	assert.Len(t, p.SpacesStack, 2)

	p.NextTag() // first <d2>, adds b:w
	assert.Equal(t, map[string]string{"z": "a", "w": "b"}, p.Spaces)
	assert.Len(t, p.SpacesStack, 3)

	type v struct{}
	p.DecodeElement(&v{})
	// Scope must be back to root's: b:w no longer leaks and the stack shrank.
	assert.Equal(t, map[string]string{"z": "a"}, p.Spaces)
	assert.Len(t, p.SpacesStack, 2)

	p.NextTag() // second <d2>
	assert.Equal(t, map[string]string{"z": "a"}, p.Spaces)
}

func Test_xmlBaseResolve(t *testing.T) {
	tests := []struct {
		base string
		ref  string
		want string
	}{
		{"http://example.com/a/b", "x", "http://example.com/a/x"},
		{"http://example.com/a/b/", "x", "http://example.com/a/b/x"},
		{"http://example.com/a/b?old=1", "?new=2", "http://example.com/a/b?new=2"},
		{"http://example.com/a/b?old=1", "#part", "http://example.com/a/b?old=1#part"},
		{"http://example.com/a/b", "", "http://example.com/a/b"},
	}

	for i, tt := range tests {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			base, err := url.Parse(tt.base)
			require.NoError(t, err)
			require.NotNil(t, base)

			got, err := xmlBaseResolve(base, tt.ref)
			require.NoError(t, err)
			require.NotNil(t, got)
			assert.Equal(t, tt.want, got.String())
		})
	}
}

func TestXMLBase(t *testing.T) {
	crReader := func(charset string, input io.Reader) (io.Reader, error) {
		return input, nil
	}
	r := bytes.NewBufferString(`<root xml:base="https://example.org/path/"><d2 xml:base="relative/">foo</d2><d2 xml:base="/absolute">bar</d2><d2>baz</d2></root>`)
	p := NewXMLPullParser(r, false, crReader)

	type v struct{}

	// move to root
	p.NextTag()
	assert.Equal(t, "root", p.Name)
	assert.Equal(t, "https://example.org/path/", p.BaseStack.Top().String())

	// decode first <d2>
	p.NextTag()
	assert.Equal(t, "d2", p.Name)
	assert.Equal(t, "https://example.org/path/relative/", p.BaseStack.Top().String())

	resolved, err := p.XmlBaseResolveUrl("test")
	require.NoError(t, err)
	assert.Equal(t, "https://example.org/path/relative/test", resolved.String())
	p.DecodeElement(&v{})

	// decode second <d2>
	p.NextTag()
	assert.Equal(t, "d2", p.Name)
	assert.Equal(t, "https://example.org/absolute", p.BaseStack.Top().String())
	p.DecodeElement(&v{})

	// ensure xml:base is still set to root element's base
	p.NextTag()
	assert.Equal(t, "d2", p.Name)
	assert.Equal(t, "https://example.org/path/", p.BaseStack.Top().String())
}

func TestXmlBaseResolveUrlDoesNotMutateBase(t *testing.T) {
	crReader := func(charset string, input io.Reader) (io.Reader, error) {
		return input, nil
	}

	r := bytes.NewBufferString(`<root xml:base="https://example.org/a/b/"><d/></root>`)
	p := NewXMLPullParser(r, false, crReader)

	p.NextTag() // root, base is https://example.org/a/b
	before := p.BaseStack.Top().String()

	resolved, err := p.XmlBaseResolveUrl("x")
	require.NoError(t, err)
	assert.Equal(t, "https://example.org/a/b/x", resolved.String())

	// The stacked base must be unchanged by the resolution.
	assert.Equal(t, before, p.BaseStack.Top().String())
}

func TestXmlBaseSurvivesContainerClose(t *testing.T) {
	crReader := func(charset string, input io.Reader) (io.Reader, error) {
		return input, nil
	}

	// <child> has no xml:base of its own; closing it must not discard the root's
	// base for the following <after>.
	r := bytes.NewBufferString(`<root xml:base="http://example.org/a/"><child></child><after></after></root>`)
	p := NewXMLPullParser(r, false, crReader)

	p.NextTag() // <root>
	p.NextTag() // <child>
	p.NextTag() // </child>  (processEndToken pops a base)
	p.NextTag() // <after>
	assert.Equal(t, "after", p.Name)

	got, err := p.XmlBaseResolveUrl("rel")
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, "http://example.org/a/rel", got.String())
}

func toNextStart(t *testing.T, p *XMLPullParser) {
	for {
		tok, err := p.NextToken()
		if err != nil {
			t.Error(err)
			t.FailNow()
		}
		if tok == StartTag {
			break
		}
	}
}

func TestNextText(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
		wantErr  bool
	}{
		{
			name:     "simple text",
			input:    "<root>simple text</root>",
			expected: "simple text",
			wantErr:  false,
		},
		{
			name:     "empty text",
			input:    "<root></root>",
			expected: "",
			wantErr:  false,
		},
		{
			name:     "mixed content",
			input:    "<root>text<child/>text2</root>",
			expected: "",
			wantErr:  true,
		},
		{
			name:     "whitespace text",
			input:    "<root>  \t\n  </root>",
			expected: "  \t\n  ",
			wantErr:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := NewXMLPullParser(bytes.NewBufferString(tt.input), true, nil)

			// Move to first start tag
			_, err := p.NextTag()
			require.NoError(t, err)

			result, err := p.NextText()
			if tt.wantErr {
				assert.Error(t, err)
				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestSkip(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantErr bool
		errorAs any
	}{
		{
			name: "skip simple element",
			input: `<root>
						<skip>content to skip</skip>
						<keep>content to keep</keep>
					</root>`,
		},
		{
			name: "skip nested elements",
			input: `<root>
						<skip>
							<child1>skip this</child1>
							<child2>and this</child2>
						</skip>
						<keep>content to keep</keep>
					</root>`,
		},
		{
			name: "skip with attributes",
			input: `<root>
						<skip attr="value">
							<child attr2="value2">skip this</child>
						</skip>
						<keep>content to keep</keep>
					</root>`,
		},
		{
			name:    "skip truncated",
			input:   `<root><skipme><deep>`,
			wantErr: true,
			errorAs: new(xml.SyntaxError),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := NewXMLPullParser(bytes.NewBufferString(tt.input), true, nil)

			// Move to root
			_, err := p.NextTag()
			require.NoError(t, err)

			// Move to skip element
			_, err = p.NextTag()
			require.NoError(t, err)

			// Skip the element
			err = p.Skip()
			switch {
			case tt.errorAs != nil:
				t.Log(err)
				require.ErrorAs(t, err, &tt.errorAs)
				return
			case tt.wantErr:
				t.Log(err)
				require.Error(t, err)
				return
			}
			require.NoError(t, err)

			// Verify we're at the keep element
			_, err = p.NextTag()
			require.NoError(t, err)
			assert.Equal(t, "keep", p.Name)
		})
	}
}

func TestSpecialCases(t *testing.T) {
	tests := []struct {
		name          string
		input         string
		expectedTypes []XMLEventType
	}{
		{
			name:  "processing instruction",
			input: `<?target data?><root/>`,
			expectedTypes: []XMLEventType{
				ProcessingInstruction,
				StartTag,
				EndTag,
				EndDocument,
			},
		},
		{
			name:  "comments",
			input: `<!-- comment --><root/>`,
			expectedTypes: []XMLEventType{
				Comment,
				StartTag,
				EndTag,
				EndDocument,
			},
		},
		{
			name:  "mixed content",
			input: `<root>text<child/>text</root>`,
			expectedTypes: []XMLEventType{
				StartTag,
				Text,
				StartTag,
				EndTag,
				Text,
				EndTag,
				EndDocument,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Logf("Starting test case: %s with input: %s", tt.name, tt.input)
			p := NewXMLPullParser(bytes.NewBufferString(tt.input), true, nil)

			var events []XMLEventType
			for {
				event, err := p.NextToken()
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				events = append(events, event)
				t.Logf("Event: %s (Name: %s, Text: %q)", p.EventName(event), p.Name, p.Text())

				// Stop when we reach EndDocument
				if event == EndDocument {
					break
				}
			}

			assert.Equal(t, tt.expectedTypes, events, "Event sequence mismatch")
		})
	}
}

// EndTag events must carry the element's namespace so ExpectAll can validate
// end tags (issue #29).
func TestEndTagSpacePopulated(t *testing.T) {
	doc := `<a:x xmlns:a="http://ns">v</a:x>`
	p := NewXMLPullParser(bytes.NewReader([]byte(doc)), false, nil)

	for {
		tok, err := p.NextToken()
		require.NoError(t, err)
		require.NotEqual(t, EndDocument, "no end tag seen")
		if tok == EndTag {
			break
		}
	}

	assert.Equal(t, "http://ns", p.Space, "Space on EndTag")
	require.NoError(t, p.ExpectAll(EndTag, "http://ns", "x"),
		"ExpectAll on end tag")
}

// The synthetic EndTag left behind by DecodeElement must carry the decoded
// element's namespace too.
func TestDecodeElementEndTagSpace(t *testing.T) {
	doc := `<root xmlns:a="http://ns"><a:x><n>1</n></a:x></root>`
	p := NewXMLPullParser(bytes.NewReader([]byte(doc)), false, nil)

	for {
		tok, err := p.NextToken()
		require.NoError(t, err)
		if tok == StartTag && p.Name == "x" {
			break
		}
	}

	var v struct {
		N int `xml:"n"`
	}
	require.NoError(t, p.DecodeElement(&v), "DecodeElement")
	require.NoError(t, p.ExpectAll(EndTag, "http://ns", "x"),
		"ExpectAll on synthetic end tag")
}

// A foreign-namespaced attribute must not shadow the plain attribute with
// the same local name (issue #31).
func TestAttributePrefersUnNamespaced(t *testing.T) {
	doc := `<root xmlns:o="http://other" o:href="WRONG" href="right"/>`
	p := NewXMLPullParser(bytes.NewReader([]byte(doc)), false, nil)

	_, err := p.NextTag()
	require.NoError(t, err)
	assert.Equal(t, "right", p.Attribute("href"), "Attribute(href)")
}

// When only a namespaced attribute exists it is still returned by local name.
func TestAttributeNamespacedFallback(t *testing.T) {
	doc := `<root xmlns:o="http://other" o:href="only"/>`
	p := NewXMLPullParser(bytes.NewReader([]byte(doc)), false, nil)

	_, err := p.NextTag()
	require.NoError(t, err)
	assert.Equal(t, "only", p.Attribute("href"), "Attribute(href)")
}

func TestAttributeNS(t *testing.T) {
	doc := `<root xmlns:o="http://other" href="WRONG" o:href="right"/>`
	p := NewXMLPullParser(bytes.NewReader([]byte(doc)), false, nil)

	_, err := p.NextTag()
	require.NoError(t, err)
	assert.Equal(t, "right", p.AttributeNS("href", "http://other"),
		"Attribute(href)")
}

func TestBaseURLWhitespace(t *testing.T) {
	doc := `<root xml:base="  http://example.org/dir/  "><child/></root>`
	p := NewXMLPullParser(bytes.NewReader([]byte(doc)), false, nil)

	_, err := p.NextTag() // <root>
	require.NoError(t, err)
	require.NotNil(t, p.BaseStack.Top())

	resolved, err := p.XmlBaseResolveUrl("x")
	require.NoError(t, err)
	assert.Equal(t, "http://example.org/dir/x", resolved.String())
}
