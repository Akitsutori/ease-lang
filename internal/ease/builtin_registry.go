package ease

type Capability string

const (
	CapPure    Capability = "pure"
	CapFSRead  Capability = "fs-read"
	CapFSWrite Capability = "fs-write"
	CapNet     Capability = "net"
	CapSysExec Capability = "sys-exec"
	CapSysEnv  Capability = "sys-env"
	CapUI      Capability = "ui"
	CapMedia   Capability = "media"
)

type builtinSpec struct {
	Arity        int
	Sig          string
	Desc         string
	InternalHint string
	IsVoid       bool
	VoidLabel    string
	Capability   Capability
}

// builtinRegistry is the single source of truth for all Ease built-in metadata.
var builtinRegistry = map[string]builtinSpec{
	// Public built-ins (33)
	"ask":      {Arity: 1, Sig: "ask <prompt>", Desc: "Read a UTF-8/NFC line from stdin and return it as `text`.", Capability: CapUI},
	"size":     {Arity: 1, Sig: "size <container_or_text>", Desc: "Return the element count of a container (`sequence`, `set`, `bag`, `map`, `grid`) or rune length of `text`.", Capability: CapPure},
	"count":    {Arity: 2, Sig: "count <bag_seq_or_grid> <item>", Desc: "Count occurrences of `<item>` in a `bag`, `sequence`, or `grid`.", Capability: CapPure},
	"range":    {Arity: 2, Sig: "range <start> <end>", Desc: "Build an inclusive integer `sequence<number>` from `start` to `end`.", Capability: CapPure},
	"append":   {Arity: 2, Sig: "append <seq> <item>", Desc: "Return a new `sequence` with an item appended.", Capability: CapPure},
	"concat":   {Arity: 2, Sig: "concat <seq_a> <seq_b>", Desc: "Return a new `sequence` containing all elements of `<seq_a>` followed by `<seq_b>`.", Capability: CapPure},
	"include":  {Arity: 2, Sig: "include <set_or_bag> <item>", Desc: "Return a new `set` or `bag` with `<item>` added.", Capability: CapPure},
	"exclude":  {Arity: 2, Sig: "exclude <set_bag_or_map> <item>", Desc: "Return a new `set`, `bag`, or `map` with `<item>` removed (all copies in `set`/`map`, one copy in `bag`).", Capability: CapPure},
	"merge":    {Arity: 2, Sig: "merge <set_bag_or_map_a> <set_bag_or_map_b>", Desc: "Return the union of two sets, the multiset sum of two bags, or the disjoint union of two maps.", Capability: CapPure},
	"insert":   {Arity: 3, Sig: "insert <map> <key> <val>", Desc: "Return a new `map` with `<key>` inserted (fails if `<key>` already exists).", Capability: CapPure},
	"upsert":   {Arity: 3, Sig: "upsert <map> <key> <val>", Desc: "Return a new `map` with `<key>` set to `<val>` (inserts if new, replaces if existing).", Capability: CapPure},
	"keys":     {Arity: 1, Sig: "keys <map>", Desc: "Return the keys of a `map` as a `set`.", Capability: CapPure},
	"slice":    {Arity: 3, Sig: "slice <seq_or_text> <start> <end>", Desc: "Return a 1-based inclusive sub-slice (clamped to `1..len`).", Capability: CapPure},
	"split":    {Arity: 2, Sig: "split <text> <sep>", Desc: "Split `text` by separator `sep` into a `sequence<text>`.", Capability: CapPure},
	"join":     {Arity: 2, Sig: "join <text_seq> <sep>", Desc: "Join a `sequence<text>` with separator `sep` into `text`.", Capability: CapPure},
	"trim":     {Arity: 1, Sig: "trim <text>", Desc: "Strip leading and trailing whitespace from `text`.", Capability: CapPure},
	"upper":    {Arity: 1, Sig: "upper <text>", Desc: "Convert `text` to uppercase.", Capability: CapPure},
	"lower":    {Arity: 1, Sig: "lower <text>", Desc: "Convert `text` to lowercase.", Capability: CapPure},
	"replace":  {Arity: 3, Sig: "replace <text> <old> <new>", Desc: "Replace all non-empty occurrences of `old` with `new`.", Capability: CapPure},
	"contains": {Arity: 2, Sig: "contains <container_or_text> <item>", Desc: "Condition checking whether `text` contains substring `item` or a container (`sequence`, `set`, `bag`, `map`, `grid`) contains `item` (key for `map`).", Capability: CapPure},
	"sum":      {Arity: 1, Sig: "sum <num_container>", Desc: "Sum all numbers in a `sequence`, `set`, `bag`, or `grid` of numbers.", Capability: CapPure},
	"avg":      {Arity: 1, Sig: "avg <num_container>", Desc: "Compute the arithmetic mean of a non-empty `sequence`, `set`, `bag`, or `grid` of numbers.", Capability: CapPure},
	"sort":     {Arity: 1, Sig: "sort <container> [by <key1> [, <key2> ...]]", Desc: "Return a stably sorted `sequence` (optionally projected by one or more keys, with closed literal unions sorted in declaration order).", Capability: CapPure},
	"abs":      {Arity: 1, Sig: "abs <number>", Desc: "Return the absolute value of a `number`.", Capability: CapPure},
	"floor":    {Arity: 1, Sig: "floor <number>", Desc: "Round a `number` down to the nearest integer.", Capability: CapPure},
	"round":    {Arity: 1, Sig: "round <number>", Desc: "Round a `number` to the nearest integer.", Capability: CapPure},
	"min":      {Arity: 2, Sig: "min <a> <b>", Desc: "Return the smaller of two numbers.", Capability: CapPure},
	"max":      {Arity: 2, Sig: "max <a> <b>", Desc: "Return the larger of two numbers.", Capability: CapPure},
	"type":     {Arity: 1, Sig: "type <value>", Desc: "Return the runtime type name of `<value>` as `text`.", Capability: CapPure},
	"fields":   {Arity: 1, Sig: "fields <record_or_map>", Desc: "Return the field/key names of a record or map as `sequence<text>`.", Capability: CapPure},
	"put":      {Arity: 2, Sig: "put <inbox> <value>", Desc: "Send a value into a typed `inbox` (`void` statement).", IsVoid: true, Capability: CapPure},
	"close":    {Arity: 1, Sig: "close <inbox>", Desc: "Close an `inbox` idempotently (`void` statement).", IsVoid: true, Capability: CapPure},

	// Internal stdlib primitives (23)
	"http_call":         {Arity: 1, InternalHint: "network:fetch / network:send / network:request", Capability: CapNet},
	"net_serve_http":    {Arity: 2, InternalHint: "network:serve_http", Capability: CapNet},
	"net_reply_text":    {Arity: 3, InternalHint: "network:reply_text", IsVoid: true, VoidLabel: "network:reply_text", Capability: CapNet},
	"net_reply_html":    {Arity: 3, InternalHint: "network:reply_html", IsVoid: true, VoidLabel: "network:reply_html", Capability: CapNet},
	"net_reply_json":    {Arity: 3, InternalHint: "network:reply_json", IsVoid: true, VoidLabel: "network:reply_json", Capability: CapNet},
	"net_serve_tcp":     {Arity: 2, InternalHint: "network:serve_tcp", Capability: CapNet},
	"net_send":          {Arity: 2, InternalHint: "network:tcp_send", IsVoid: true, VoidLabel: "network:tcp_send", Capability: CapNet},
	"screen_open":       {Arity: 2, InternalHint: "screen:open", IsVoid: true, VoidLabel: "screen:open", Capability: CapMedia},
	"screen_clear":      {Arity: 2, InternalHint: "screen:clear", IsVoid: true, VoidLabel: "screen:clear", Capability: CapMedia},
	"screen_draw":       {Arity: 2, InternalHint: "screen:draw", IsVoid: true, VoidLabel: "screen:draw", Capability: CapMedia},
	"screen_blit":       {Arity: 2, InternalHint: "screen:blit", IsVoid: true, VoidLabel: "screen:blit", Capability: CapMedia},
	"screen_texture":    {Arity: 2, InternalHint: "screen:texture", Capability: CapMedia},
	"screen_normals":    {Arity: 2, InternalHint: "screen:normals", Capability: CapPure},
	"screen_render":     {Arity: 2, InternalHint: "screen:render", IsVoid: true, VoidLabel: "screen:render", Capability: CapMedia},
	"screen_show":       {Arity: 1, InternalHint: "screen:show", Capability: CapMedia},
	"screen_aim":        {Arity: 1, InternalHint: "screen:aim", Capability: CapPure},
	"screen_project":    {Arity: 3, InternalHint: "screen:project", Capability: CapPure},
	"screen_export_glb": {Arity: 2, InternalHint: "screen:exportGlb", Capability: CapFSWrite},
	"screen_export_png": {Arity: 2, InternalHint: "screen:exportPng", Capability: CapFSWrite},
	"rand_roll":         {Arity: 2, InternalHint: "random:roll", Capability: CapPure},
	"rand_pick":         {Arity: 1, InternalHint: "random:pick", Capability: CapPure},
	"rand_shuffle":      {Arity: 1, InternalHint: "random:shuffle", Capability: CapPure},
	"math_sin":          {Arity: 1, InternalHint: "math:sin", Capability: CapPure},
	"math_cos":          {Arity: 1, InternalHint: "math:cos", Capability: CapPure},
	"math_tan":          {Arity: 1, InternalHint: "math:tan", Capability: CapPure},
	"math_atan2":        {Arity: 2, InternalHint: "math:atan2", Capability: CapPure},
	"math_sqrt":         {Arity: 1, InternalHint: "math:sqrt", Capability: CapPure},
	"math_pow":          {Arity: 2, InternalHint: "math:pow", Capability: CapPure},
	"math_exp":          {Arity: 1, InternalHint: "math:exp", Capability: CapPure},
	"math_log":          {Arity: 1, InternalHint: "math:log", Capability: CapPure},
	"math_noise":        {Arity: 2, InternalHint: "math:noise", Capability: CapPure},
	"math_pnoise":       {Arity: 4, InternalHint: "math:pnoise", Capability: CapPure},
	"math_fbm":          {Arity: 5, InternalHint: "math:fbm", Capability: CapPure},
	"synth_play":        {Arity: 1, InternalHint: "synth:play", IsVoid: true, VoidLabel: "synth:play", Capability: CapMedia},
	"synth_stop":        {Arity: 0, InternalHint: "synth:stop", IsVoid: true, VoidLabel: "synth:stop", Capability: CapMedia},
	"sys_args":          {Arity: 0, InternalHint: "system.arguments", Capability: CapSysEnv},
	"sys_env":           {Arity: 0, InternalHint: "system.environment", Capability: CapSysEnv},
	"sys_exit":          {Arity: 1, InternalHint: "system:exit", IsVoid: true, VoidLabel: "system:exit", Capability: CapPure},
	"sys_remove":        {Arity: 1, InternalHint: "system:remove", IsVoid: true, VoidLabel: "system:remove", Capability: CapFSWrite},
	"sys_load":          {Arity: 1, InternalHint: "system:load", Capability: CapFSRead},
	"sys_save":          {Arity: 2, InternalHint: "system:save", IsVoid: true, VoidLabel: "system:save", Capability: CapFSWrite},
	"sys_stat":          {Arity: 1, InternalHint: "system:stat", Capability: CapFSRead},
	"sys_list":          {Arity: 1, InternalHint: "system:list", Capability: CapFSRead},
	"sys_mkdir":         {Arity: 1, InternalHint: "system:mkdir", IsVoid: true, VoidLabel: "system:mkdir", Capability: CapFSWrite},
	"sys_move":          {Arity: 2, InternalHint: "system:move", IsVoid: true, VoidLabel: "system:move", Capability: CapFSWrite},
	"sys_copy":          {Arity: 2, InternalHint: "system:copy", IsVoid: true, VoidLabel: "system:copy", Capability: CapFSWrite},
	"sys_append":        {Arity: 2, InternalHint: "system:append_file", IsVoid: true, VoidLabel: "system:append_file", Capability: CapFSWrite},
	"sys_cwd":           {Arity: 0, InternalHint: "system:cwd", Capability: CapSysEnv},
	"sys_sleep":         {Arity: 1, InternalHint: "system:sleep", IsVoid: true, VoidLabel: "system:sleep", Capability: CapPure},
	"sys_run":           {Arity: 1, InternalHint: "system:run", Capability: CapSysExec},
	"sys_now":           {Arity: 0, InternalHint: "system:now", Capability: CapPure},
	"sys_clock":         {Arity: 0, InternalHint: "system:clock", Capability: CapPure},
	"test_set_now":      {Arity: 1, InternalHint: "testing:now", IsVoid: true, VoidLabel: "testing:now", Capability: CapPure},
	"test_set_clock":    {Arity: 1, InternalHint: "testing:clock", IsVoid: true, VoidLabel: "testing:clock", Capability: CapPure},
	"test_advance":      {Arity: 1, InternalHint: "testing:advance", IsVoid: true, VoidLabel: "testing:advance", Capability: CapPure},
	"test_enable_memfs": {Arity: 0, InternalHint: "testing:memfs", IsVoid: true, VoidLabel: "testing:memfs", Capability: CapPure},
	"text_detect":       {Arity: 1, InternalHint: "text:detect", Capability: CapPure},
	"text_decode":       {Arity: 2, InternalHint: "text:decode", Capability: CapPure},
	"text_recover":      {Arity: 3, InternalHint: "text:recover", Capability: CapPure},
	"text_extract":      {Arity: 2, InternalHint: "text:extract", Capability: CapPure},
}

func internalBuiltinHint(name string) (string, bool) {
	spec, ok := builtinRegistry[name]
	if !ok || spec.InternalHint == "" {
		return "", false
	}
	return spec.InternalHint, true
}

func buildBuiltinArities() map[string]int {
	out := make(map[string]int, len(builtinRegistry))
	for name, spec := range builtinRegistry {
		out[name] = spec.Arity
	}
	return out
}

func buildBuiltinDocs() map[string]lspBuiltinDoc {
	out := make(map[string]lspBuiltinDoc, len(builtinRegistry)+1)
	// `say` is a statement keyword (`TOK_SAY`), not a built-in function, but LSP hover/completion documents it alongside built-ins.
	out["say"] = lspBuiltinDoc{
		sig:  "say <value>",
		desc: "Print a value followed by a newline (`void` statement).",
	}
	for name, spec := range builtinRegistry {
		if spec.InternalHint == "" {
			out[name] = lspBuiltinDoc{sig: spec.Sig, desc: spec.Desc}
		}
	}
	return out
}
