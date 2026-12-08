package ease

// TokenType identifies the lexical kind of a token in Ease source code.
type TokenType string

const (
	TOK_EOF     TokenType = "EOF"
	TOK_NEWLINE TokenType = "NEWLINE"

	TOK_IDENT         TokenType = "IDENT"
	TOK_NUMBER        TokenType = "NUMBER"
	TOK_STRING        TokenType = "STRING"
	TOK_INTERP_STRING TokenType = "INTERP_STRING"

	// Keywords
	TOK_TO      TokenType = "to"
	TOK_IMPORT  TokenType = "import"
	TOK_DEF     TokenType = "def"
	TOK_WITH    TokenType = "with"
	TOK_WHERE   TokenType = "where"
	TOK_UPDATE  TokenType = "update"
	TOK_END     TokenType = "end"
	TOK_TEST    TokenType = "test"
	TOK_STEP    TokenType = "step"
	TOK_IF      TokenType = "if"
	TOK_EXPECT  TokenType = "expect"
	TOK_IS      TokenType = "is"
	TOK_SAY     TokenType = "say"
	TOK_AS      TokenType = "as"
	TOK_OF      TokenType = "of"
	TOK_RETURNS TokenType = "returns"
	TOK_ELSE    TokenType = "else"
	TOK_LOOP    TokenType = "loop"
	TOK_FOR     TokenType = "for"
	TOK_IN      TokenType = "in"
	TOK_FIRST   TokenType = "first"
	TOK_LAST    TokenType = "last"
	TOK_GET     TokenType = "get"
	TOK_FILTER  TokenType = "filter"
	TOK_SWARM   TokenType = "swarm"
	TOK_SPAWN   TokenType = "spawn"
	TOK_INBOX   TokenType = "inbox"
	TOK_TAKE    TokenType = "take"
	TOK_MATCH   TokenType = "match"
	TOK_AND     TokenType = "and"
	TOK_OR      TokenType = "or"
	TOK_NOT     TokenType = "not"
	TOK_ANY     TokenType = "any"
	TOK_NONE    TokenType = "none"

	TOK_TEXT        TokenType = "text"
	TOK_NUMBER_KW   TokenType = "number"
	TOK_SEQUENCE_KW TokenType = "sequence"
	TOK_SET_KW      TokenType = "set"
	TOK_BAG_KW      TokenType = "bag"
	TOK_MAP_KW      TokenType = "map"
	TOK_GRID_KW     TokenType = "grid"

	// Punctuation & Operators
	TOK_ARROW  TokenType = "->"
	TOK_LPAREN TokenType = "("
	TOK_RPAREN TokenType = ")"
	TOK_COMMA  TokenType = ","
	TOK_DOT    TokenType = "."
	TOK_COLON  TokenType = ":"
	TOK_PIPE   TokenType = "|"
	TOK_ASSIGN TokenType = "="

	TOK_LT  TokenType = "<"
	TOK_LTE TokenType = "<="
	TOK_GT  TokenType = ">"
	TOK_GTE TokenType = ">="

	TOK_PLUS  TokenType = "+"
	TOK_MINUS TokenType = "-"
	TOK_STAR  TokenType = "*"
	TOK_SLASH TokenType = "/"
	TOK_MOD   TokenType = "%"
)

var keywords = map[string]TokenType{
	"to":       TOK_TO,
	"import":   TOK_IMPORT,
	"def":      TOK_DEF,
	"with":     TOK_WITH,
	"where":    TOK_WHERE,
	"update":   TOK_UPDATE,
	"end":      TOK_END,
	"test":     TOK_TEST,
	"step":     TOK_STEP,
	"if":       TOK_IF,
	"expect":   TOK_EXPECT,
	"is":       TOK_IS,
	"say":      TOK_SAY,
	"as":       TOK_AS,
	"of":       TOK_OF,
	"returns":  TOK_RETURNS,
	"else":     TOK_ELSE,
	"loop":     TOK_LOOP,
	"for":      TOK_FOR,
	"in":       TOK_IN,
	"first":    TOK_FIRST,
	"last":     TOK_LAST,
	"get":      TOK_GET,
	"filter":   TOK_FILTER,
	"swarm":    TOK_SWARM,
	"spawn":    TOK_SPAWN,
	"inbox":    TOK_INBOX,
	"take":     TOK_TAKE,
	"match":    TOK_MATCH,
	"and":      TOK_AND,
	"or":       TOK_OR,
	"not":      TOK_NOT,
	"any":      TOK_ANY,
	"none":     TOK_NONE,
	"text":     TOK_TEXT,
	"number":   TOK_NUMBER_KW,
	"sequence": TOK_SEQUENCE_KW,
	"set":      TOK_SET_KW,
	"bag":      TOK_BAG_KW,
	"map":      TOK_MAP_KW,
	"grid":     TOK_GRID_KW,
}

// StringSegment represents either literal text or an embedded `{expr}` slice inside an interpolated string.
type StringSegment struct {
	IsExpr bool
	Text   string
	Line   int
	Col    int
}

// Token represents one lexical unit with 1-based source coordinates.
type Token struct {
	Type     TokenType
	Lexeme   string
	Line     int
	Col      int
	Segments []StringSegment
}
