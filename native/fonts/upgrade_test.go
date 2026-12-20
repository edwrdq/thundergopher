package fonts

// mapped.go reaches into go-text's Font with reflect and unsafe, and saves
// memory only as long as go-text keeps slices of the table buffers it read.
// Both can change silently with an upgrade, so go-text is pinned. To upgrade:
//
//  1. Read what changed in font.NewFont and opentype.Loader: do tables still
//     come from ReadAt, are they still kept as []byte slices, and does nothing
//     write to them or keep them as strings or unsafe pointers?
//  2. Update fontByteFields from the failure of TestFontLayoutIsAsReviewed,
//     after checking that rebaser.walk handles every new entry. Entries ending
//     in "interface" hide their implementations from this list: diff those too.
//  3. Run the tests on a machine with CFF (CJK) and CBDT (colour emoji) fonts
//     installed, so that TestSystemFontTablesAreMapped does not skip.
//  4. Update typesettingVersion.

import (
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	tfont "github.com/go-text/typesetting/font"
)

const typesettingVersion = "v0.3.5"

func TestTypesettingIsPinned(t *testing.T) {
	const module = "github.com/go-text/typesetting"
	gomod, err := os.ReadFile("../../go.mod")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, line := range strings.Split(string(gomod), "\n") {
		f := strings.Fields(strings.TrimPrefix(strings.TrimSpace(line), "require "))
		if i := slices.Index(f, module); i >= 0 {
			got = append(got, strings.Join(f[i:min(len(f), i+2)], " "))
		}
	}
	want := module + " " + typesettingVersion
	if len(got) != 1 || got[0] != want {
		t.Errorf("go.mod has %q, want only %q.\nnative/fonts/mapped.go depends on go-text internals: "+
			"before changing the version, follow the steps at the top of native/fonts/upgrade_test.go.", got, want)
	}
}

// byteFields lists the field paths of typ that can reach a []byte, and those
// that hide what they reach.
func byteFields(typ reflect.Type) []string {
	var out []string
	open := map[reflect.Type]bool{}
	var walk func(reflect.Type, string)
	walk = func(t reflect.Type, path string) {
		switch t.Kind() {
		case reflect.Slice, reflect.Array, reflect.Pointer, reflect.Map:
			if t.Kind() == reflect.Slice && t.Elem().Kind() == reflect.Uint8 {
				out = append(out, path+" []byte")
				return
			}
			if t.Kind() == reflect.Map {
				walk(t.Key(), path+"[key]")
			}
			walk(t.Elem(), path+"[]")
		case reflect.Struct:
			if open[t] {
				out = append(out, path+" recursive "+t.String())
				return
			}
			open[t] = true
			for i := range t.NumField() {
				walk(t.Field(i).Type, path+"."+t.Field(i).Name)
			}
			delete(open, t)
		case reflect.Interface, reflect.Func, reflect.Chan, reflect.UnsafePointer, reflect.Uintptr:
			out = append(out, path+" "+t.Kind().String()+" "+t.String())
		}
	}
	walk(typ, "Font")
	return out
}

// fontByteFields is byteFields of font.Font in typesettingVersion.
const fontByteFields = `
Font.Cmap interface font.Cmap
Font.cff[].userStrings[] []byte
Font.cff[].fdSelect interface cff.fdSelect
Font.cff[].Charstrings[] []byte
Font.cff[].fontName []byte
Font.cff[].globalSubrs[] []byte
Font.cff[].localSubrs[][] []byte
Font.cff2[].fdSelect interface cff.fdSelect
Font.cff2[].Charstrings[] []byte
Font.cff2[].globalSubrs[] []byte
Font.cff2[].fonts[].localSubrs[] []byte
Font.post.names interface font.postGlyphNames
Font.svg[].svg []byte
Font.glyf[].Data interface tables.GlyphData
Font.bitmap[].subTables[].index interface font.bitmapIndex
Font.sbix[].GlyphDatas[].Data []byte
Font.STAT[].axisValues.Values[] interface tables.AxisValue
Font.COLR[].baseGlyphList.paintRecords[].Paint interface tables.PaintTable
Font.COLR[].LayerList.paintTables[] interface tables.PaintTable
Font.COLR[].ClipList.clips[].ClipBox interface tables.ClipBox
Font.names.stringData []byte
Font.GDEF.GlyphClassDef interface tables.ClassDef
Font.GDEF.AttachList.Coverage interface tables.Coverage
Font.GDEF.LigCaretList.Coverage interface tables.Coverage
Font.GDEF.LigCaretList.LigGlyphs[].CaretValues[] interface tables.CaretValue
Font.GDEF.MarkAttachClass interface tables.ClassDef
Font.GDEF.MarkGlyphSetsDef.Coverages[] interface tables.Coverage
Font.Ankr.lookupTable interface tables.AATLookup
Font.Ankr.glyphDataTable []byte
Font.Ltag.stringData []byte
Font.Morx[].Subtables[].Data interface interface { font.isMorxSubtable() }
Font.Kern[].Data interface interface { font.isKernSubtable() }
Font.Kerx[].Data interface interface { font.isKernSubtable() }
Font.GSUB.Lookups[].Subtables[] interface tables.GSUBLookup
Font.GPOS.Lookups[].Subtables[] interface tables.GPOSLookup
`

func TestFontLayoutIsAsReviewed(t *testing.T) {
	got := byteFields(reflect.TypeFor[tfont.Font]())
	want := strings.Split(strings.TrimSpace(fontByteFields), "\n")
	for _, f := range want {
		if !slices.Contains(got, f) {
			t.Errorf("gone from font.Font: %s", f)
		}
	}
	for _, f := range got {
		if !slices.Contains(want, f) {
			t.Errorf("new in font.Font: %s", f)
		}
	}
	if t.Failed() {
		t.Log("go-text's layout changed: follow the steps at the top of upgrade_test.go")
	}
}
