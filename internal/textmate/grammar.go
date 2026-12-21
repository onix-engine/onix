// Package textmate tokenizes the built-in languages into TextMate scopes.
// Grammars describe word classes and delimiters. Line states can be compared
// to reuse an unchanged suffix after an edit.
package textmate

import (
	"path/filepath"
	"strings"
	"sync"
	"weak"
)

type language struct {
	id, root, suffix         string
	aliases, keywords, types string
	lineComment              string
	flags                    flags
}

type flags uint16

const (
	cBlock flags = 1 << iota
	singleQuote
	multilineQuote
	rawBacktick
	template
	tripleDouble
	tripleSingle
	markup
	nestedComment
	foldWords
	doubledQuote
)

const jsWords = "async await break case catch class const continue debugger default delete do else export extends finally for from function get if import in instanceof let new of return set static super switch this throw try typeof var void while with yield"
const cWords = "auto break case const continue default do else enum extern for goto if register return sizeof static struct switch typedef union volatile while"
const cTypes = "bool char double float int long short signed unsigned void"

const javaWords = "abstract assert break case catch class const continue default do else enum extends final finally for goto if implements import instanceof interface native new package permits private protected public record return sealed static strictfp super switch synchronized this throw throws transient try var volatile while yield"
const javaTypes = "boolean byte char double float int long short void Object String"

var languages = [...]language{
	{id: "go", root: "source.go", suffix: "go", keywords: "break case chan const continue default defer else fallthrough for func go goto if import interface map package range return select struct switch type var", types: "any bool byte comparable complex64 complex128 error float32 float64 int int8 int16 int32 int64 rune string uint uint8 uint16 uint32 uint64 uintptr", lineComment: "//", flags: cBlock | singleQuote | rawBacktick},
	{id: "gomod", root: "source.go.mod", suffix: "go.mod", aliases: "go.mod", keywords: "module go toolchain godebug require exclude replace retract tool ignore"},
	{id: "gowork", root: "source.go.work", suffix: "go.work", aliases: "go.work", keywords: "go toolchain godebug use replace"},
	{id: "javascript", root: "source.js", suffix: "js", aliases: "js mjs cjs", keywords: jsWords, lineComment: "//", flags: cBlock | singleQuote | template},
	{id: "jsx", root: "source.js.jsx", suffix: "jsx", aliases: "javascriptreact", keywords: jsWords, lineComment: "//", flags: cBlock | singleQuote | template},
	{id: "typescript", root: "source.ts", suffix: "ts", aliases: "ts mts cts", keywords: jsWords + " abstract as declare enum interface keyof namespace private protected public readonly satisfies type", types: "any bigint boolean never number object string symbol unknown", lineComment: "//", flags: cBlock | singleQuote | template},
	{id: "tsx", root: "source.tsx", suffix: "tsx", aliases: "typescriptreact", keywords: jsWords + " abstract as declare enum interface keyof namespace private protected public readonly satisfies type", types: "any bigint boolean never number object string symbol unknown", lineComment: "//", flags: cBlock | singleQuote | template},
	{id: "python", root: "source.python", suffix: "python", aliases: "py pyw python3", keywords: "and as assert async await break case class continue def del elif else except finally for from global if import in is lambda match nonlocal not or pass raise return try while with yield", types: "bool bytes dict float int list set str tuple", lineComment: "#", flags: singleQuote | tripleDouble | tripleSingle},
	{id: "rust", root: "source.rust", suffix: "rust", aliases: "rs", keywords: "as async await break const continue crate dyn else enum extern fn for if impl in let loop match mod move mut pub ref return self Self static struct super trait type unsafe use where while", types: "bool char f32 f64 i8 i16 i32 i64 i128 isize str u8 u16 u32 u64 u128 usize", lineComment: "//", flags: cBlock | singleQuote | nestedComment},
	{id: "c", root: "source.c", suffix: "c", aliases: "h", keywords: cWords, types: cTypes, lineComment: "//", flags: cBlock | singleQuote},
	{id: "cpp", root: "source.cpp", suffix: "cpp", aliases: "c++ cc cxx hpp hh hxx", keywords: cWords + " alignas catch class constexpr delete explicit friend namespace new noexcept nullptr operator override private protected public template this throw try typename using virtual", types: cTypes, lineComment: "//", flags: cBlock | singleQuote},
	{id: "csharp", root: "source.cs", suffix: "cs", aliases: "cs c# c_sharp", keywords: "abstract as async await base break case catch class const continue default delegate do else enum event finally for foreach if in interface internal is lock namespace new override private protected public readonly ref return static struct switch this throw try using var virtual while", types: "bool byte char decimal double float int long object short string uint ulong void", lineComment: "//", flags: cBlock | singleQuote},
	{id: "html", root: "text.html.basic", suffix: "html", aliases: "htm", flags: markup},
	{id: "vue", root: "text.html.vue", suffix: "vue", flags: markup},
	{id: "xml", root: "text.xml", suffix: "xml", aliases: "svg xhtml", flags: markup},
	{id: "css", root: "source.css", suffix: "css", keywords: "important media supports keyframes", flags: cBlock | singleQuote},
	{id: "json", root: "source.json", suffix: "json", aliases: "jsonl ndjson geojson webmanifest har"},
	{id: "jsonc", root: "source.json.comments", suffix: "jsonc", aliases: "code-workspace tsconfig.json jsconfig.json", lineComment: "//", flags: cBlock},
	{id: "json5", root: "source.json5", suffix: "json5", lineComment: "//", flags: cBlock | singleQuote},
	{id: "toml", root: "source.toml", suffix: "toml", aliases: "cargo.lock pipfile"},
	{id: "ini", root: "source.ini", suffix: "ini", aliases: "cfg editorconfig gitconfig gitmodules npmrc pylintrc flake8 pip.conf"},
	{id: "properties", root: "source.java-properties", suffix: "properties", aliases: "java-properties"},
	{id: "dotenv", root: "source.dotenv", suffix: "dotenv", aliases: "env", flags: multilineQuote},
	{id: "csv", root: "text.csv", suffix: "csv", flags: multilineQuote | doubledQuote},
	{id: "tsv", root: "text.tsv", suffix: "tsv", flags: multilineQuote | doubledQuote},
	{id: "hcl", root: "source.hcl", suffix: "hcl", aliases: "tf tfvars terraform", keywords: "terraform resource data provider variable output locals module backend dynamic for in if lifecycle provisioner connection moved import check validation required_providers", types: "string number bool list map set object tuple any", lineComment: "//", flags: cBlock},
	{id: "gitignore", root: "source.ignore", suffix: "ignore", aliases: "ignore dockerignore npmignore prettierignore eslintignore"},
	{id: "dockerfile", root: "source.dockerfile", suffix: "dockerfile", aliases: "docker containerfile", keywords: "add arg cmd copy entrypoint env expose from healthcheck label maintainer onbuild run shell stopsignal user volume workdir", flags: foldWords | singleQuote},
	{id: "makefile", root: "source.makefile", suffix: "makefile", aliases: "make mk mak gnumakefile", keywords: "define endef ifdef ifndef ifeq ifneq else endif include sinclude export unexport override private vpath undefine", lineComment: "#", flags: singleQuote},
	{id: "proto", root: "source.proto", suffix: "proto", aliases: "protobuf proto2 proto3", keywords: "edition enum export extend extensions group import local map max message oneof option optional package public repeated required reserved returns rpc service stream syntax to weak", types: "bool bytes double fixed32 fixed64 float int32 int64 sfixed32 sfixed64 sint32 sint64 string uint32 uint64", lineComment: "//", flags: cBlock | singleQuote},
	{id: "yaml", root: "source.yaml", suffix: "yaml", aliases: "yml", lineComment: "#", flags: singleQuote | multilineQuote},
	{id: "shellscript", root: "source.shell", suffix: "shell", aliases: "sh bash zsh ksh shell bashrc zshrc", keywords: "case do done elif else esac export fi for function if in local readonly return then until while", lineComment: "#", flags: singleQuote | multilineQuote},
	{id: "markdown", root: "text.html.markdown", suffix: "markdown", aliases: "md mdown mkd"},
	{id: "cmake", root: "source.cmake", suffix: "cmake", aliases: "cmakelists.txt", keywords: "if else endif foreach endforeach function endfunction macro endmacro", lineComment: "#"},
	{id: "vimdoc", root: "text.vim-help", suffix: "vim-help"},
	{id: "emacs-lisp", root: "source.emacs.lisp", suffix: "el", aliases: "el elc eld elisp emacs spacemacs _emacs emacs.desktop abbrev_defs project.ede cask eask easkfile gnus viper", keywords: "and cond defconst defcustom defmacro defun defvar if lambda let or progn quote setq while", lineComment: ";"},
	{id: "git-commit", root: "text.git-commit", suffix: "git-commit", aliases: "commit_editmsg merge_msg", lineComment: "#"},
	{id: "java", root: "source.java", suffix: "java", aliases: "jav", keywords: javaWords, types: javaTypes, lineComment: "//", flags: cBlock | singleQuote | tripleDouble},
	{id: "kotlin", root: "source.kotlin", suffix: "kotlin", aliases: "kt kts", keywords: "abstract actual annotation as break by catch class companion const constructor continue crossinline data delegate do dynamic else enum expect external field file final finally for fun get if import in infix init inline inner interface internal is lateinit noinline object open operator out override package private protected public reified return sealed set super suspend tailrec this throw try typealias typeof val var vararg when where while", types: "Any Boolean Byte Char Double Float Int Long Nothing Short String Unit", lineComment: "//", flags: cBlock | nestedComment | singleQuote | tripleDouble},
	{id: "groovy", root: "source.groovy", suffix: "groovy", aliases: "gradle gvy", keywords: javaWords + " as def in trait", types: javaTypes, lineComment: "//", flags: cBlock | singleQuote | tripleDouble | tripleSingle},
	{id: "swift", root: "source.swift", suffix: "swift", keywords: "actor any as associatedtype async await break case catch class continue convenience default defer deinit do else enum extension fallthrough fileprivate final for func get guard if import in indirect init inout internal is let mutating nonisolated open operator override private protocol public repeat required rethrows return self Self set some static struct subscript super switch throw throws try typealias var where while", types: "Any Bool Character Double Float Int Int8 Int16 Int32 Int64 Never Optional String UInt UInt8 UInt16 UInt32 UInt64 Void", lineComment: "//", flags: cBlock | nestedComment | tripleDouble},
	{id: "objective-c", root: "source.objc", suffix: "objc", aliases: "m objc objectivec", keywords: cWords + " autoreleasepool class dynamic end implementation interface optional property protocol required selector synthesize", types: cTypes + " BOOL Class id instancetype NSInteger NSObject NSString NSUInteger SEL", lineComment: "//", flags: cBlock | singleQuote},
	{id: "dart", root: "source.dart", suffix: "dart", keywords: "abstract as assert async await base break case catch class const continue covariant default deferred do else enum export extends extension external factory final finally for get hide if implements import in interface is late library mixin new of on operator part required rethrow return sealed set show static super switch sync this throw try typedef var when while with yield", types: "bool double dynamic Function int List Map Never num Object Set String void", lineComment: "//", flags: cBlock | nestedComment | singleQuote | tripleDouble | tripleSingle},
	{id: "ruby", root: "source.ruby", suffix: "ruby", aliases: "rb rake gemspec gemfile rakefile", keywords: "alias and begin break case class def defined do else elsif end ensure for if in module next not or redo rescue retry return self super then undef unless until when while yield", types: "Array Class Float Hash Integer Module Object String Symbol", lineComment: "#", flags: singleQuote | multilineQuote},
	{id: "php", root: "source.php", suffix: "php", aliases: "php8 phtml", keywords: "abstract and array as break callable case catch class clone const continue declare default do echo else elseif empty enddeclare endfor endforeach endif endswitch endwhile enum extends final finally fn for foreach function global goto if implements include include_once instanceof insteadof interface isset match namespace new or print private protected public readonly require require_once return static switch throw trait try unset use var while xor yield", types: "bool float int iterable mixed never object string void", lineComment: "//", flags: cBlock | singleQuote | multilineQuote | foldWords},
	{id: "lua", root: "source.lua", suffix: "lua", keywords: "and break do else elseif end for function goto if in local not or repeat return then until while", lineComment: "--", flags: singleQuote},
	{id: "sql", root: "source.sql", suffix: "sql", keywords: "add all alter and any as asc begin between by case check column commit constraint create cross database default delete desc distinct drop else end except exists fetch foreign from full grant group having in index inner insert intersect into is join key left like limit not offset on or order outer over partition primary references returning right rollback row rows select set table then union unique update using values view when where window with", types: "bigint binary bit blob boolean char date decimal double float int integer interval json numeric real smallint text time timestamp varchar", lineComment: "--", flags: cBlock | singleQuote | multilineQuote | foldWords | doubledQuote},
	{id: "powershell", root: "source.powershell", suffix: "powershell", aliases: "ps1 psm1 psd1 pwsh", keywords: "begin break catch class clean continue data default do dynamicparam else elseif end enum exit filter finally for foreach from function if in param process return switch throw trap try until using while workflow", types: "array bool byte char datetime decimal double float hashtable int long object string void", lineComment: "#", flags: singleQuote | multilineQuote | foldWords},
	{id: "glsl", root: "source.glsl", suffix: "glsl", aliases: "vert frag geom comp tesc tese", keywords: "attribute break buffer case centroid coherent const continue default discard do else flat for highp if in inout invariant layout lowp mediump out precision readonly return smooth struct switch uniform varying void volatile while writeonly", types: "bool bvec2 bvec3 bvec4 double float int ivec2 ivec3 ivec4 mat2 mat3 mat4 sampler2D samplerCube uint uvec2 uvec3 uvec4 vec2 vec3 vec4", lineComment: "//", flags: cBlock},
	{id: "hlsl", root: "source.hlsl", suffix: "hlsl", aliases: "hlsli", keywords: "break case cbuffer const continue default discard do else for groupshared if in inline inout out register return static struct switch while", types: "bool Buffer double float float2 float3 float4 float3x3 float4x4 half int int2 int3 int4 RWTexture2D SamplerState Texture2D TextureCube uint uint2 uint3 uint4 void", lineComment: "//", flags: cBlock},
	{id: "wgsl", root: "source.wgsl", suffix: "wgsl", keywords: "alias break case const const_assert continue continuing default diagnostic discard else enable fn for if let loop override requires return struct switch var while", types: "array atomic bool f16 f32 i32 mat2x2 mat3x3 mat4x4 ptr sampler texture_2d texture_cube u32 vec2 vec3 vec4 vec2f vec3f vec4f vec2i vec3i vec4i vec2u vec3u vec4u", lineComment: "//", flags: cBlock | nestedComment},
}

// Grammar is immutable. The cache shares the word index across live documents.
type Grammar struct {
	*language
	words map[string]kind
}

func (g *Grammar) ID() string   { return g.id }
func (g *Grammar) Root() string { return g.root }

var cache struct {
	entries [len(languages)]weak.Pointer[Grammar]
	sync.Mutex
}

// Select resolves a filename or a fence language ID. Reuse an active grammar
// even if the idle cache was released between opening two files.
func Select(name string, active *Grammar) *Grammar {
	base := strings.ToLower(filepath.Base(strings.TrimSpace(name)))
	// Environment and build variants keep their grammar before the suffix.
	switch {
	case strings.HasSuffix(base, ".dockerignore"):
		base = "dockerignore"
	case strings.HasPrefix(base, ".env."):
		base = "dotenv"
	case strings.HasPrefix(base, "dockerfile."), strings.HasPrefix(base, "containerfile."):
		base = "dockerfile"
	case strings.HasPrefix(base, "makefile."):
		base = "makefile"
	default:
		base = strings.TrimPrefix(base, ".")
	}
	for base != "" {
		for i := range languages {
			l := &languages[i]
			if base == l.id || containsWord(l.aliases, base) {
				if active != nil && active.language == l {
					return active
				}
				return grammarFor(i)
			}
		}
		_, base, _ = strings.Cut(base, ".")
	}
	return nil
}

func grammarFor(index int) *Grammar {
	cache.Lock()
	defer cache.Unlock()
	if g := cache.entries[index].Value(); g != nil {
		return g
	}
	l := &languages[index]
	g := &Grammar{language: l}
	if l.keywords != "" || l.types != "" {
		g.words = make(map[string]kind)
	}
	for word := range strings.FieldsSeq(l.keywords) {
		g.words[word] = keyword
	}
	for word := range strings.FieldsSeq(l.types) {
		g.words[word] = typeName
	}
	if l.id == "sql" || l.id == "php" {
		g.words["true"], g.words["false"], g.words["null"] = constant, constant, constant
	}
	cache.entries[index] = weak.Make(g)
	return g
}

func containsWord(list, word string) bool {
	for candidate := range strings.FieldsSeq(list) {
		if candidate == word {
			return true
		}
	}
	return false
}

func ReleaseCache() {
	cache.Lock()
	clear(cache.entries[:])
	cache.Unlock()
}
