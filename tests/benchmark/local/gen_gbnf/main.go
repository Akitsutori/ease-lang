package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type trieNode struct {
	children map[byte]*trieNode
	isEnd    bool
	ruleName string
}

func newTrie() *trieNode {
	return &trieNode{children: make(map[byte]*trieNode)}
}

func (n *trieNode) insert(word string) {
	cur := n
	for i := 0; i < len(word); i++ {
		ch := word[i]
		nxt, ok := cur.children[ch]
		if !ok {
			nxt = newTrie()
			cur.children[ch] = nxt
		}
		cur = nxt
	}
	cur.isEnd = true
}

func (n *trieNode) matchesExcluded(word string) bool {
	cur := n
	for i := 0; i < len(word); i++ {
		nxt, ok := cur.children[word[i]]
		if !ok {
			return false
		}
		cur = nxt
	}
	return cur.isEnd
}

var (
	identStartBytes []byte
	identContBytes  []byte
)

func init() {
	for c := byte('A'); c <= byte('Z'); c++ {
		identStartBytes = append(identStartBytes, c)
		identContBytes = append(identContBytes, c)
	}
	identStartBytes = append(identStartBytes, '_')
	identContBytes = append(identContBytes, '_')
	for c := byte('a'); c <= byte('z'); c++ {
		identStartBytes = append(identStartBytes, c)
		identContBytes = append(identContBytes, c)
	}
	for c := byte('0'); c <= byte('9'); c++ {
		identContBytes = append(identContBytes, c)
	}
	slices.Sort(identStartBytes)
	slices.Sort(identContBytes)
}

func formatCharClassComplement(allowed []byte, excluded map[byte]bool) string {
	var kept []byte
	for _, b := range allowed {
		if !excluded[b] {
			kept = append(kept, b)
		}
	}
	if len(kept) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteByte('[')
	i := 0
	for i < len(kept) {
		j := i
		for j+1 < len(kept) && kept[j+1] == kept[j]+1 {
			j++
		}
		if j-i >= 2 {
			b.WriteByte(kept[i])
			b.WriteByte('-')
			b.WriteByte(kept[j])
		} else {
			for k := i; k <= j; k++ {
				b.WriteByte(kept[k])
			}
		}
		i = j + 1
	}
	b.WriteByte(']')
	return b.String()
}

func emitExclusionTrie(rulePrefix string, words []string) string {
	root := newTrie()
	for _, w := range words {
		root.insert(w)
	}

	var lines []string
	nextID := 0
	var assignNames func(node *trieNode, path string)
	assignNames = func(node *trieNode, path string) {
		if path == "" {
			node.ruleName = rulePrefix
		} else {
			nextID++
			node.ruleName = fmt.Sprintf("%s-n%d", rulePrefix, nextID)
		}
		var keys []byte
		for k := range node.children {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			assignNames(node.children[k], path+string(k))
		}
	}
	assignNames(root, "")

	var emit func(node *trieNode, isRoot bool)
	emit = func(node *trieNode, isRoot bool) {
		var keys []byte
		excludedChars := make(map[byte]bool)
		for k := range node.children {
			keys = append(keys, k)
			excludedChars[k] = true
		}
		slices.Sort(keys)

		var parts []string
		for _, k := range keys {
			parts = append(parts, fmt.Sprintf("%q %s", string(k), node.children[k].ruleName))
		}
		allowed := identContBytes
		if isRoot {
			allowed = identStartBytes
		}
		if rest := formatCharClassComplement(allowed, excludedChars); rest != "" {
			parts = append(parts, rest+" id-tail")
		}
		rhs := strings.Join(parts, " | ")
		if !isRoot && !node.isEnd {
			rhs = "(" + rhs + ")?"
		}
		lines = append(lines, fmt.Sprintf("%s ::= %s", node.ruleName, rhs))

		for _, k := range keys {
			emit(node.children[k], false)
		}
	}
	emit(root, true)
	return strings.Join(lines, "\n")
}

func simulateTrieAccepts(root *trieNode, s string) bool {
	if len(s) == 0 {
		return false
	}
	isStart := func(b byte) bool {
		return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_'
	}
	isCont := func(b byte) bool {
		return isStart(b) || (b >= '0' && b <= '9')
	}
	if !isStart(s[0]) {
		return false
	}
	for i := 1; i < len(s); i++ {
		if !isCont(s[i]) {
			return false
		}
	}
	return !root.matchesExcluded(s)
}

func main() {
	lhsExcluded := []string{
		// Keywords & core tokens
		"import", "def", "to", "test", "step", "returns", "if", "else", "end",
		"for", "each", "in", "loop", "take", "match", "spawn", "put",
		"close", "say", "save", "expect", "swarm", "stop", "error",
		"with", "where", "by", "of", "as", "or", "and", "not", "is",
		"any", "none", "it",
		// Containers & type words
		"number", "text", "sequence", "set", "bag", "map", "grid", "inbox",
		// Built-ins
		"filter", "sort", "update", "first", "last", "get", "slice", "load",
		"ask", "size", "count", "type", "abs", "floor", "round", "upper",
		"lower", "fields", "sum", "avg", "trim", "range", "append", "concat",
		"include", "exclude", "merge", "insert", "keys", "split", "join",
		"contains", "min", "max", "replace",
		// Stdlib modules
		"random", "screen", "network", "synth", "system",
		// Forbidden / foreign traps
		"main", "void", "bool", "true", "false", "while", "elif", "break",
		"continue", "return", "null", "None", "let", "var", "const",
		"fn", "func", "function", "decode_json", "encode_json", "for_each",
	}
	fieldExcluded := []string{"end", "else"}

	// Self-test trie correctness
	lhsTrie := newTrie()
	for _, w := range lhsExcluded {
		lhsTrie.insert(w)
	}
	mustReject := []string{
		"def", "to", "step", "grid", "map", "where", "void", "main", "fields", "while",
		"size", "count", "it", "in", "is", "as", "or", "first", "last", "get",
		"filter", "sort", "update", "random", "screen", "network", "synth", "system",
		"bool", "true", "false", "None", "return", "decode_json", "for_each",
	}
	for _, w := range mustReject {
		if simulateTrieAccepts(lhsTrie, w) {
			fmt.Fprintf(os.Stderr, "self-test failed: lhs-ident must reject %q\n", w)
			os.Exit(1)
		}
	}
	mustAccept := []string{
		"items", "it_val", "grid2", "order", "main_fn", "count_above", "system_snapshot",
		"filter_rows", "bytes", "lines", "acc", "raw_text", "cols", "box", "scene",
		"i", "x", "g", "m", "LinePair", "TicketId", "ByteInfo", "palette",
	}
	for _, w := range mustAccept {
		if !simulateTrieAccepts(lhsTrie, w) {
			fmt.Fprintf(os.Stderr, "self-test failed: lhs-ident must accept %q\n", w)
			os.Exit(1)
		}
	}

	lhsTrieRules := emitExclusionTrie("lhs-ident", lhsExcluded)
	fieldTrieRules := emitExclusionTrie("field-ident", fieldExcluded)

	grammar := strings.TrimSpace(`
# Formal GBNF grammar for the Ease programming language (generated by gen_gbnf).
# Enforces bracket-free syntax, keyword-excluded identifier DFA, 'end'-closed blocks,
# unbounded 1+ space indentation, exact built-in/stdlib arities, and named 'with' fields.

root ::= "\n"* top-item ("\n"+ top-item)* ("\n"? "` + "```" + `")? "\n"?

indent     ::= " "+
id-tail    ::= [a-zA-Z0-9_]*
number-lit ::= [0-9]+ ("." [0-9]+)?
dquote-str ::= "\"" dquote-char* "\""
dquote-char ::= [^"\n\\{] | "\\" ["\\nrt{}] | "{" [^}\n]* "}"
squote-str ::= "'" [^'\n]* "'"
string-lit ::= dquote-str | squote-str

# Top-level items (strictly keyword-started)
top-item ::= import-decl | def-decl | func-decl | test-block | step-block

import-decl ::= "import " (std-mod | string-lit " as " lhs-ident) "\n"
std-mod     ::= "random" | "screen" | "network" | "synth" | "system"

def-decl  ::= "def " lhs-ident ("\n" rec-field+ "end\n" | " = " def-rhs "\n")
rec-field ::= indent field-ident " = " rec-field-rhs "\n"
rec-field-rhs ::= "number" | "text" | "grid of " elem-type | expr

def-rhs    ::= union-rhs | domain-rhs | const-rhs
union-rhs  ::= union-atom (" | " union-atom)+
union-atom ::= string-lit | number-lit | var-ref | std-type
domain-rhs ::= "number " num-cmp " " term-expr (" " ("and" | "or") " " num-cmp " " term-expr)?
const-rhs  ::= string-lit | "-"? number-lit | "(" expr ")" | var-ref | std-val

func-decl ::= "to " lhs-ident ((" " lhs-ident) ((" " lhs-ident) ((" " lhs-ident) ((" " lhs-ident) ((" " lhs-ident) (" " lhs-ident)?)?)?)?)?)? (" returns " type-expr)? "\n" stmt-line* "end\n"

test-block ::= "test " string-lit "\n" ("\n" | indent (expect-stmt | stmt-body))* "end\n"
step-block ::= "step " dquote-str "\n" ("\n" | indent (step-expect-stmt | stmt-body))+ "end\n"

# Types (forbids bare 'grid', 'map', 'void', and 'sequence of map')
std-type  ::= "network.network" | "network.http_request" | "network.http_response" | "network.tcp_client" | "screen.screen" | "screen.event" | "screen.event_kind" | "screen.fps_mode" | "screen.circle" | "screen.box" | "screen.line" | "screen.triangle" | "screen.label" | "screen.shape" | "screen.drawable" | "screen.scene" | "screen.frame_state" | "synth.melody" | "synth.wave_kind" | "synth.repeat_mode" | "system.command" | "system.process_report"
std-val   ::= "system.ok" | "system.arguments" | "system.environment"
type-expr ::= "number" | "text" | std-type | ("sequence" | "set" | "bag" | "grid" | "inbox") " of " elem-type | "map of " type-expr " by " key-type | var-ref
elem-type ::= "number" | "text" | std-type | var-ref
key-type  ::= "number" | "text" | std-type | var-ref

# Statements inside blocks
stmt-line ::= "\n" | indent stmt-body
stmt-body ::= if-stmt | for-block | loop-stmt | take-stmt | match-stmt | spawn-stmt | put-stmt | close-stmt | say-stmt | save-stmt | return-stmt | std-proc-stmt | lhs-stmt

if-stmt   ::= "if " expr (" -> " ("end" | "stop" | expr) "\n" | "\n" stmt-line* (indent "else\n" stmt-line*)? indent "end\n")
for-block ::= "for each in " expr "\n" stmt-line* indent "end\n"
loop-stmt ::= "loop\n" stmt-line* indent "end\n"
take-stmt ::= "take " expr "\n" stmt-line* indent "end\n"

match-stmt ::= "match " expr "\n" match-arm+ (indent "else" (" -> " expr "\n" | "\n" stmt-line*))? indent "end\n"
match-arm  ::= indent string-lit (" -> " expr "\n" | "\n" stmt-line*)

spawn-stmt  ::= "spawn " lhs-ident (":" field-ident)? (" " arg)+ "\n"
put-stmt    ::= "put " arg " " arg "\n"
close-stmt  ::= "close " expr "\n"
say-stmt    ::= "say " expr "\n"
save-stmt   ::= "save " arg " " arg (" as " ("text" | "json" | "csv" | "bytes"))? "\n"
expect-stmt      ::= "expect " expr (" is " ("not ")? "error")? "\n"
step-expect-stmt ::= "expect " expr "\n"
return-stmt ::= "-> " ("end" | "stop" | expr) "\n"

std-proc-stmt ::= "network:reply_text " arg " " arg " " arg "\n" | "network:reply_json " arg " " arg " " arg "\n" | "network:tcp_send " arg " " arg "\n" | "screen:open " arg " " arg "\n" | "screen:clear " arg " " arg "\n" | "screen:draw " arg " " arg "\n" | "synth:play " arg "\n" | "synth:stop\n" | "system:exit " arg "\n" | "system:remove " arg "\n"

lhs-stmt ::= lhs-ident (" = " assign-rhs | ":" field-ident (" " arg)* "\n" | (" " arg)+ "\n")

assign-rhs ::= rhs-block | projection-expr | expr "\n"
rhs-block  ::= map-block | grid-block | with-block | seq-rec-block | match-rhs-block

map-block       ::= "map of " type-expr " by " key-type " with\n" (indent expr " -> " expr "\n")+ indent "end\n"
grid-block      ::= "grid of " elem-type "\n" (indent arg (" " arg)* "\n")+ indent "end\n"
with-block      ::= (std-type | var-ref) " with\n" (indent field-ident " = " expr "\n")+ indent "end\n"
seq-rec-block   ::= "sequence of " (std-type | var-ref) " with\n" (indent field-assign (", " field-assign)* "\n")+ indent "end\n"
match-rhs-block ::= "match " expr "\n" match-arm+ (indent "else -> " expr "\n")? indent "end\n"

projection-expr ::= ("swarm ")? "for each in " expr " -> " expr "\n"

# Flat expressions (non-left-recursive)
expr      ::= term-expr expr-tail*
expr-tail ::= " " binop " " term-expr | " is " ("not " ("error" | term-expr) | "error" | term-expr) | " as " cast-target (" or " term-expr)?
binop     ::= "+" | "-" | "*" | "/" | "%" | "<=" | ">=" | "<" | ">" | "and" | "or"
num-cmp   ::= "<=" | ">=" | "<" | ">"

cast-target   ::= "json" | "csv" | "bytes" | type-expr
field-assigns ::= field-assign (", " field-assign)*
field-assign  ::= field-ident " = " term-expr (" " ("+" | "-" | "*" | "/") " " term-expr)*

term-expr ::= ("not " | "-")? primary-expr

primary-expr ::= quantifier-expr | filter-expr | sort-expr | update-expr | builtin-expr | std-val-call | container-expr | load-expr | record-capable | std-val | literal-only

quantifier-expr ::= ("any" | "none") " " arg " where " expr
filter-expr     ::= "filter " arg " where " expr
sort-expr       ::= "sort " arg (" by " "-"? var-ref (", " "-"? var-ref)*)?
update-expr     ::= "update " arg (" where " expr " with " field-assigns | " " arg " " arg (" " arg)?)

builtin-expr ::= builtin-1 " " arg | builtin-2 " " arg " " arg | builtin-3 " " arg " " arg " " arg | "get " arg " " arg (" " arg)? (" or " term-expr)?
builtin-1    ::= "ask" | "size" | "type" | "abs" | "floor" | "round" | "upper" | "lower" | "fields" | "sum" | "avg" | "trim" | "keys" | "first" | "last"
builtin-2    ::= "count" | "range" | "append" | "concat" | "include" | "exclude" | "merge" | "split" | "join" | "contains" | "min" | "max"
builtin-3    ::= "insert" | "replace" | "slice"

std-val-call ::= "random:roll " arg " " arg | "random:pick " arg | "random:shuffle " arg | "network:fetch " arg " " arg | "network:send " arg " " arg " " arg | "network:serve_http " arg " " arg | "network:serve_tcp " arg " " arg | "screen:present " arg " " arg | "screen:show " arg | "system:run " arg | "system:now" | "system:clock"

container-expr ::= ("sequence" | "set" | "bag") (" of " elem-type | " " arg (", " "\n"? " "* arg)*) | "map of " type-expr " by " key-type | "grid width " arg " height " arg " of " arg | "inbox of " type-expr

load-expr ::= "load " arg (" as " ("text" | "json" | "csv" | "bytes"))? (" or " term-expr)?

record-capable ::= (std-type | paren-expr | user-or-var) (" with " field-assigns)?
paren-expr     ::= "(" expr ")" ("." field-ident)*
literal-only   ::= number-lit | string-lit

user-or-var ::= "it" ("." field-ident)* | lhs-ident (":" field-ident (" " arg)* | ("." field-ident)* (" " arg)*)
var-ref     ::= ("it" | lhs-ident) ("." field-ident)*
arg         ::= "-"? (number-lit | string-lit | paren-expr | std-val | std-type | var-ref)
`)

	out := grammar + "\n\n# Excluded keyword/builtin DFA for variable & function identifiers\n" + lhsTrieRules + "\n\n# Field identifiers (excludes only 'end' and 'else')\n" + fieldTrieRules + "\n"

	outPath := filepath.Join(".", "ease.gbnf")
	if err := os.WriteFile(outPath, []byte(out), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "write ease.gbnf: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Generated %s (%d bytes, %d lines)\n", outPath, len(out), strings.Count(out, "\n")+1)
}
