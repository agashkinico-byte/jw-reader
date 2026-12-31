// Package jwpub unpacks, decrypts (AES-128-CBC + zlib), and queries .jwpub archives
// and their internal SQLite databases using 100% pure Go (CGO_ENABLED=0).
package jwpub

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	_ "modernc.org/sqlite"
)

var (
	jwpubXorKey, _ = hex.DecodeString("11cbb5587e32846d4c26790c633da289f66fe5842a3a585ce1bc3a294af5ada7")
	mediaSrcRe     = regexp.MustCompile(`(?i)jwpub-media://([^"'\s<>]+)`)
	safeFolderRe   = regexp.MustCompile(`[^A-Za-z0-9._-]+`)
	mepsDocLinkRe  = regexp.MustCompile(`(?i)jwpub://p/[^:/]+:(\d+)`)
	verseIDRe      = regexp.MustCompile(`id="v(\d+)-(\d+)-(\d+)(?:-\d+)?"`)
)

// Manifest represents the top-level manifest.json inside a .jwpub archive.
type Manifest struct {
	Name        string              `json:"name"`
	Publication ManifestPublication `json:"publication"`
}

type ManifestPublication struct {
	FileName        string                 `json:"fileName"`
	Title           string                 `json:"title"`
	ShortTitle      string                 `json:"shortTitle"`
	DisplayTitle    string                 `json:"displayTitle"`
	Symbol          string                 `json:"symbol"`
	UniqueSymbol    string                 `json:"uniqueSymbol"`
	UndatedSymbol   string                 `json:"undatedSymbol"`
	Year            int                    `json:"year"`
	IssueID         int                    `json:"issueId"`
	IssueTagNumber  int                    `json:"issueTagNumber"`
	IssueNumber     int                    `json:"issueNumber"`
	Language        int                    `json:"language"`
	SchemaVersion   int                    `json:"schemaVersion"`
	PublicationType string                 `json:"publicationType"`
	Categories      []string               `json:"categories"`
	Attributes      []string               `json:"attributes"`
	IssueAttributes []string               `json:"issueAttributes"`
	IssueProperties map[string]interface{}         `json:"issueProperties"`
	Images          []ManifestImage        `json:"images"`
}

type ManifestImage struct {
	Type     string `json:"type"`
	Signature string `json:"signature"`
	FileName string `json:"fileName"`
	Path     string `json:"path"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
}

// ExtractedPackage contains paths and metadata after unpacking a .jwpub file.
type ExtractedPackage struct {
	ExtractedDir string
	FolderName   string
	ContentsDir  string
	DBPath       string
	CoverPath    string
	Manifest     Manifest
}

// TOCItem represents a node in the publication table of contents tree.
type TOCItem struct {
	ID           int        `json:"id"`
	ParentID     int        `json:"parent_id"`
	Title        string     `json:"title"`
	ContextTitle string     `json:"context_title"`
	DocumentID   *int       `json:"document_id"`
	Children     []*TOCItem `json:"children"`
}

// TOCResult holds the full table of contents plus quick lookup arrays.
type TOCResult struct {
	Items        []*TOCItem     `json:"items"`
	FlatDocIDs   []int          `json:"flat_doc_ids"`
	DefaultDocID *int           `json:"default_doc_id"`
	MepsToDocID  map[string]int `json:"-"`
}

// DocumentResult represents a decoded article/chapter HTML with footnotes and navigation.
type DocumentResult struct {
	DocumentID     int               `json:"document_id"`
	MepsDocumentID *int              `json:"meps_document_id"`
	ChapterNumber  *int              `json:"chapter_number,omitempty"`
	Class          string            `json:"class"`
	Title          string            `json:"title"`
	Subtitle       string            `json:"subtitle"`
	ContextTitle   string            `json:"context_title"`
	HTML           string            `json:"html"`
	Footnotes      map[string]string `json:"footnotes"`
	PrevDocID      *int              `json:"prev_doc_id"`
	NextDocID      *int              `json:"next_doc_id"`
}

// WeekDocumentInfo identifies the meeting article corresponding to a week date.
type WeekDocumentInfo struct {
	DocumentID   int    `json:"document_id"`
	Title        string `json:"title"`
	ContextTitle string `json:"context_title"`
	FirstDate    int    `json:"first_date"`
	LastDate     int    `json:"last_date"`
}

// MarginalRef represents a marginal parallel verse citation block.
type MarginalRef struct {
	Book       int          `json:"book"`
	Chapter    int          `json:"chapter"`
	VerseStart int          `json:"verse_start"`
	VerseEnd   int          `json:"verse_end,omitempty"`
	Label      string       `json:"label"`
	Verses     []BibleVerse `json:"verses"`
}

// StudyNoteEntry represents a Study Note from nwtsty VerseCommentary.
type StudyNoteEntry struct {
	ID    int    `json:"id"`
	Label string `json:"label"`
	HTML  string `json:"html"`
}

// RsgEntry represents a Research Guide (`rsg`) entry for a verse or chapter.
type RsgEntry struct {
	Verse int    `json:"verse"`
	Label string `json:"label"`
	HTML  string `json:"html"`
}

// BibleVerseStudyData holds the 3-block Study Bible + Research Guide payload.
type BibleVerseStudyData struct {
	Book              int              `json:"book"`
	Chapter           int              `json:"chapter"`
	Verse             int              `json:"verse"`
	BibleVerseID      int              `json:"bible_verse_id"`
	BookTitle         string           `json:"book_title"`
	Reference         string           `json:"reference"`
	VerseHTML         string           `json:"verse_html"`
	StudyNotes        []StudyNoteEntry `json:"study_notes"`
	Footnotes         []string         `json:"footnotes"`
	ParallelRefs      []MarginalRef    `json:"parallel_refs"`
	RsgVerseEntries   []RsgEntry       `json:"rsg_verse_entries"`
	RsgChapterEntries []RsgEntry       `json:"rsg_chapter_entries"`
	LangWritten       string           `json:"langwritten,omitempty"`
	LangBadge         string           `json:"lang_badge,omitempty"`
	BibleTitle        string           `json:"bible_title,omitempty"`
	RsgInstalled      bool             `json:"rsg_installed"`
	RsgTitle          string           `json:"rsg_title,omitempty"`
}

// DatedTextResult represents a Daily Text entry extracted from DatedText.
type DatedTextResult struct {
	DocumentID      int    `json:"document_id"`
	Caption         string `json:"caption"`
	FirstDateOffset int    `json:"first_date"`
	LastDateOffset  int    `json:"last_date"`
	HTML            string `json:"html"`
}

// BibleBook represents a row from BibleBook + chapter counts.
type BibleBook struct {
	BookNumber   int    `json:"book_number"`
	DisplayTitle string `json:"display_title"`
	ChapterTitle string `json:"chapter_title"`
	ChapterCount int    `json:"chapter_count"`
	IntroDocID   *int   `json:"intro_doc_id"`
	OutlineDocID *int   `json:"outline_doc_id"`
	BookDocID    *int   `json:"book_doc_id"`
}

// BibleVerse represents a decoded Bible verse.
type BibleVerse struct {
	VerseID int    `json:"verse_id"`
	Book    int    `json:"book"`
	Chapter int    `json:"chapter"`
	Verse   int    `json:"verse"`
	HTML    string `json:"html"`
}

// BibleChapterResult represents a full decoded Bible chapter.
type BibleChapterResult struct {
	Book          int                      `json:"book"`
	Chapter       int                      `json:"chapter"`
	BookTitle     string                   `json:"book_title"`
	ChapterTitle  string                   `json:"chapter_title"`
	TotalChapters int                      `json:"total_chapters"`
	IntroDocID    *int                     `json:"intro_doc_id"`
	HTML          string                   `json:"html"`
	Footnotes     map[string]string        `json:"footnotes"`
	Marginals     map[string][]MarginalRef `json:"marginals"`
	PrevChapter   map[string]int           `json:"prev_chapter"`
	NextChapter   map[string]int           `json:"next_chapter"`
}

// Extract unpacks a .jwpub archive into libraryRoot/<folder>/ using archive/zip.
func Extract(jwpubPath, libraryRoot string) (*ExtractedPackage, error) {
	absSrc, err := filepath.Abs(jwpubPath)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(absSrc); err != nil {
		return nil, fmt.Errorf("jwpub file not found: %w", err)
	}

	manifest, err := readManifest(absSrc)
	if err != nil {
		manifest = Manifest{}
	}

	stem := strings.TrimSuffix(filepath.Base(absSrc), filepath.Ext(absSrc))
	folderName := computeFolderName(manifest, stem)
	outDir := filepath.Join(libraryRoot, folderName)
	contentsDir := filepath.Join(outDir, "contents_unpacked")

	if err := os.MkdirAll(contentsDir, 0o755); err != nil {
		return nil, err
	}

	// Unpack outer .jwpub ZIP
	if err := unzipArchive(absSrc, outDir); err != nil {
		return nil, fmt.Errorf("failed to unpack outer jwpub zip: %w", err)
	}

	// Unpack inner `contents` ZIP if present
	contentsZip := filepath.Join(outDir, "contents")
	if fi, err := os.Stat(contentsZip); err == nil && !fi.IsDir() {
		if err := unzipArchive(contentsZip, contentsDir); err != nil {
			return nil, fmt.Errorf("failed to unpack inner contents zip: %w", err)
		}
	}

	dbPath := findSQLiteDB(contentsDir)
	if dbPath == "" {
		dbPath = findSQLiteDB(outDir)
	}
	if dbPath == "" {
		return nil, errors.New("no internal .db SQLite database found inside .jwpub")
	}

	coverPath := resolveCoverFile(contentsDir, manifest)
	return &ExtractedPackage{
		ExtractedDir: outDir,
		FolderName:   folderName,
		ContentsDir:  contentsDir,
		DBPath:       dbPath,
		CoverPath:    coverPath,
		Manifest:     manifest,
	}, nil
}

func readManifest(jwpubPath string) (Manifest, error) {
	zr, err := zip.OpenReader(jwpubPath)
	if err != nil {
		return Manifest{}, err
	}
	defer zr.Close()

	for _, f := range zr.File {
		if strings.EqualFold(filepath.Base(f.Name), "manifest.json") {
			rc, err := f.Open()
			if err != nil {
				return Manifest{}, err
			}
			defer rc.Close()
			var m Manifest
			if err := json.NewDecoder(rc).Decode(&m); err != nil {
				return Manifest{}, err
			}
			return m, nil
		}
	}
	return Manifest{}, errors.New("manifest.json not found")
}

func computeFolderName(m Manifest, fallbackStem string) string {
	pub := m.Publication
	sym := pub.Symbol
	if sym == "" {
		sym = pub.UniqueSymbol
	}
	if sym == "" {
		sym = pub.UndatedSymbol
	}
	if sym == "" {
		sym = fallbackStem
	}
	issueID := pub.IssueID
	if issueID == 0 {
		issueID = pub.IssueTagNumber
	}
	tag := ""
	if issueID != 0 {
		tag = strconv.Itoa(issueID)
	} else if pub.Year != 0 {
		tag = strconv.Itoa(pub.Year)
	}

	raw := fmt.Sprintf("%s_L%d", sym, pub.Language)
	if tag != "" {
		raw += "_" + tag
	}
	clean := strings.Trim(safeFolderRe.ReplaceAllString(raw, "_"), "_")
	if clean == "" {
		return safeFolderRe.ReplaceAllString(fallbackStem, "_")
	}
	return clean
}

func unzipArchive(zipPath, destDir string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()

	cleanDest := filepath.Clean(destDir) + string(os.PathSeparator)
	for _, f := range zr.File {
		target := filepath.Join(destDir, f.Name)
		if !strings.HasPrefix(filepath.Clean(target)+string(os.PathSeparator), cleanDest) && filepath.Clean(target) != filepath.Clean(destDir) {
			continue // protect against zip-slip
		}
		if f.FileInfo().IsDir() {
			_ = os.MkdirAll(target, 0o755)
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.Create(target)
		if err != nil {
			rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, rc)
		rc.Close()
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}

var errStopWalk = errors.New("stop walk")

func findSQLiteDB(dir string) string {
	var found string
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if strings.EqualFold(filepath.Ext(d.Name()), ".db") && found == "" {
			found = path
			return errStopWalk
		}
		return nil
	})
	return found
}

func resolveCoverFile(contentsDir string, m Manifest) string {
	preferredTypes := []string{"lsr", "sqr", "cvr", "pt", "pnr"}
	for _, t := range preferredTypes {
		for _, img := range m.Publication.Images {
			if strings.EqualFold(img.Type, t) {
				for _, cand := range []string{img.FileName, img.Path} {
					if cand == "" {
						continue
					}
					p := filepath.Join(contentsDir, filepath.Base(cand))
					if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
						return p
					}
				}
			}
		}
	}
	// Fallback: look for standard cover filenames in contents_unpacked
	entries, err := os.ReadDir(contentsDir)
	if err != nil {
		return ""
	}
	var jpgs []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		low := strings.ToLower(e.Name())
		if strings.HasSuffix(low, ".jpg") || strings.HasSuffix(low, ".jpeg") || strings.HasSuffix(low, ".png") {
			if strings.Contains(low, "lsr") || strings.Contains(low, "sqr") || strings.Contains(low, "cvr") {
				return filepath.Join(contentsDir, e.Name())
			}
			jpgs = append(jpgs, filepath.Join(contentsDir, e.Name()))
		}
	}
	sort.Strings(jpgs)
	if len(jpgs) > 0 {
		return jpgs[0]
	}
	return ""
}

// DeriveKeyIV computes the 16-byte AES-128 key and 16-byte IV for JWPUB content blobs.
func DeriveKeyIV(langIdx int, symbol string, year, issueTag int) ([]byte, []byte) {
	var card string
	if issueTag != 0 {
		card = fmt.Sprintf("%d_%s_%d_%d", langIdx, symbol, year, issueTag)
	} else {
		card = fmt.Sprintf("%d_%s_%d", langIdx, symbol, year)
	}
	sum := sha256.Sum256([]byte(card))
	xored := make([]byte, 32)
	for i := 0; i < 32; i++ {
		xored[i] = sum[i] ^ jwpubXorKey[i]
	}
	return xored[:16], xored[16:]
}

func zlibDecompress(data []byte) ([]byte, error) {
	zr, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	return io.ReadAll(zr)
}

func isLikelyUTF8HTML(b []byte) bool {
	if len(b) == 0 || !utf8.Valid(b) {
		return false
	}
	for _, c := range b {
		if c < 0x20 && c != '\t' && c != '\n' && c != '\r' {
			return false
		}
	}
	s := string(b)
	if strings.Contains(s, "<") && strings.Contains(s, ">") {
		return true
	}
	return isPrintableSample(s)
}

func isPrintableSample(s string) bool {
	n := 0
	for _, r := range s {
		if n >= 64 {
			break
		}
		if !unicode.IsPrint(r) && !unicode.IsSpace(r) {
			return false
		}
		n++
	}
	return true
}

// DecodeContentBlob decodes a JWPUB SQLite BLOB (plain UTF-8, raw zlib, or AES-128-CBC + zlib).
func DecodeContentBlob(blob []byte, langIdx int, symbol string, year, issueTag int) (string, string) {
	if len(blob) == 0 {
		return "null", ""
	}
	if isLikelyUTF8HTML(blob) {
		return "raw_utf8_bytes", string(blob)
	}
	if dec, err := zlibDecompress(blob); err == nil {
		return "zlib_utf8", string(dec)
	}

	if symbol != "" && len(blob) >= 16 && len(blob)%16 == 0 {
		type keyCand struct{ issue int }
		cands := []keyCand{{issueTag}}
		if issueTag != 0 {
			cands = append(cands, keyCand{0})
		}
		for _, c := range cands {
			key, iv := DeriveKeyIV(langIdx, symbol, year, c.issue)
			blk, err := aes.NewCipher(key)
			if err != nil {
				continue
			}
			padded := make([]byte, len(blob))
			cipher.NewCBCDecrypter(blk, iv).CryptBlocks(padded, blob)
			padLen := int(padded[len(padded)-1])
			if padLen < 1 || padLen > 16 || padLen > len(padded) {
				continue
			}
			validPad := true
			for i := len(padded) - padLen; i < len(padded); i++ {
				if int(padded[i]) != padLen {
					validPad = false
					break
				}
			}
			if !validPad {
				continue
			}
			unpadded := padded[:len(padded)-padLen]
			if dec, err := zlibDecompress(unpadded); err == nil {
				return "aes128_cbc_zlib", string(dec)
			}
			if isLikelyUTF8HTML(unpadded) {
				return "aes128_cbc_utf8", string(unpadded)
			}
		}
	}
	return "unknown_binary", ""
}

type pubCryptoMeta struct {
	LangIdx  int
	Symbol   string
	Year     int
	IssueTag int
}

func readCryptoMeta(conn *sql.DB) pubCryptoMeta {
	cols := tableColumns(conn, "Publication")
	selSym := "''"
	if cols["Symbol"] {
		selSym = "COALESCE(Symbol, '')"
	} else if cols["KeySymbol"] {
		selSym = "COALESCE(KeySymbol, '')"
	}
	selIssue := "0"
	if cols["IssueTagNumber"] {
		selIssue = "COALESCE(IssueTagNumber, 0)"
	}
	var langIdx, year, issueTag sql.NullInt64
	var symbol sql.NullString
	_ = conn.QueryRow(fmt.Sprintf(
		`SELECT COALESCE(MepsLanguageIndex, 0), %s, COALESCE(Year, 0), %s FROM Publication LIMIT 1`,
		selSym, selIssue,
	)).Scan(&langIdx, &symbol, &year, &issueTag)
	return pubCryptoMeta{
		LangIdx:  int(langIdx.Int64),
		Symbol:   symbol.String,
		Year:     int(year.Int64),
		IssueTag: int(issueTag.Int64),
	}
}

func tableExists(conn *sql.DB, name string) bool {
	var cnt int
	_ = conn.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, name).Scan(&cnt)
	return cnt > 0
}

func tableColumns(conn *sql.DB, table string) map[string]bool {
	cols := map[string]bool{}
	rows, err := conn.Query(fmt.Sprintf(`PRAGMA table_info("%s")`, table))
	if err != nil {
		return cols
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err == nil {
			cols[name] = true
		}
	}
	return cols
}

func rewriteMediaURLs(html, prefix string) string {
	p := strings.TrimRight(prefix, "/")
	if p == "" {
		return html
	}
	return mediaSrcRe.ReplaceAllString(html, p+"/$1")
}

// GetTOC reads the PublicationViewItem tree and Document metadata from a publication DB.
func GetTOC(dbPath string) (*TOCResult, error) {
	conn, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	type docInfo struct {
		ID           int
		MepsID       sql.NullInt64
		Class        string
		Title        string
		ContextTitle string
	}

	docMeta := map[int]docInfo{}
	var orderedDocs []int
	mepsToDoc := map[string]int{}

	if tableExists(conn, "Document") {
		cols := tableColumns(conn, "Document")
		selToc := "''"
		if cols["TocTitle"] {
			selToc = "COALESCE(TocTitle, '')"
		}
		selCtx := "''"
		if cols["ContextTitle"] {
			selCtx = "COALESCE(ContextTitle, '')"
		}
		selClass := "''"
		if cols["Class"] {
			selClass = "COALESCE(CAST(Class AS TEXT), '')"
		}
		rows, err := conn.Query(fmt.Sprintf(
			`SELECT DocumentId, MepsDocumentId, %s, COALESCE(Title, ''), %s, %s FROM Document ORDER BY DocumentId ASC`,
			selClass, selToc, selCtx,
		))
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var id int
				var meps sql.NullInt64
				var cls, title, tocTitle, ctx string
				if err := rows.Scan(&id, &meps, &cls, &title, &tocTitle, &ctx); err == nil {
					orderedDocs = append(orderedDocs, id)
					display := tocTitle
					if display == "" {
						display = title
					}
					if display == "" {
						display = fmt.Sprintf("Document %d", id)
					}
					docMeta[id] = docInfo{ID: id, MepsID: meps, Class: cls, Title: display, ContextTitle: ctx}
					if meps.Valid {
						mepsToDoc[strconv.FormatInt(meps.Int64, 10)] = id
					}
				}
			}
		}
	}

	var roots []*TOCItem
	var flatDocIDs []int

	if tableExists(conn, "PublicationViewItem") {
		rows, err := conn.Query(`SELECT PublicationViewItemId, ParentPublicationViewItemId, COALESCE(Title, ''), DefaultDocumentId FROM PublicationViewItem ORDER BY PublicationViewItemId ASC`)
		if err == nil {
			defer rows.Close()
			nodes := map[int]*TOCItem{}
			var order []int
			for rows.Next() {
				var itemID, parentID int
				var title string
				var defDoc sql.NullInt64
				if err := rows.Scan(&itemID, &parentID, &title, &defDoc); err != nil {
					continue
				}
				var docPtr *int
				ctx := ""
				if defDoc.Valid && defDoc.Int64 >= 0 {
					v := int(defDoc.Int64)
					docPtr = &v
					if dm, ok := docMeta[v]; ok {
						if title == "" {
							title = dm.Title
						}
						ctx = dm.ContextTitle
					}
				}
				if title == "" {
					title = fmt.Sprintf("Section %d", itemID)
				}
				nodes[itemID] = &TOCItem{
					ID:           itemID,
					ParentID:     parentID,
					Title:        title,
					ContextTitle: ctx,
					DocumentID:   docPtr,
					Children:     []*TOCItem{},
				}
				order = append(order, itemID)
			}
			for _, id := range order {
				n := nodes[id]
				if parent, ok := nodes[n.ParentID]; ok {
					parent.Children = append(parent.Children, n)
				} else {
					roots = append(roots, n)
				}
			}
			if len(roots) == 1 && roots[0].DocumentID == nil && len(roots[0].Children) > 0 {
				roots = roots[0].Children
			}
			seen := map[int]bool{}
			var collect func([]*TOCItem)
			collect = func(items []*TOCItem) {
				for _, it := range items {
					if it.DocumentID != nil && !seen[*it.DocumentID] {
						seen[*it.DocumentID] = true
						flatDocIDs = append(flatDocIDs, *it.DocumentID)
					}
					collect(it.Children)
				}
			}
			collect(roots)
		}
	}

	if len(roots) == 0 && len(orderedDocs) > 0 {
		for _, id := range orderedDocs {
			dm := docMeta[id]
			v := id
			roots = append(roots, &TOCItem{
				ID:           id,
				ParentID:     -1,
				Title:        dm.Title,
				ContextTitle: dm.ContextTitle,
				DocumentID:   &v,
				Children:     []*TOCItem{},
			})
			flatDocIDs = append(flatDocIDs, id)
		}
	}

	var defaultDoc *int
	if len(flatDocIDs) > 0 {
		d := flatDocIDs[0]
		defaultDoc = &d
		if len(flatDocIDs) > 1 && docMeta[d].Class == "39" {
			for _, cand := range flatDocIDs {
				c := docMeta[cand].Class
				if c != "39" && c != "68" {
					v := cand
					defaultDoc = &v
					break
				}
			}
		}
	}

	if roots == nil {
		roots = []*TOCItem{}
	}
	if flatDocIDs == nil {
		flatDocIDs = []int{}
	}

	return &TOCResult{
		Items:        roots,
		FlatDocIDs:   flatDocIDs,
		DefaultDocID: defaultDoc,
		MepsToDocID:  mepsToDoc,
	}, nil
}

// GetDocument decodes a single Document and its Footnotes from a publication SQLite DB.
func GetDocument(dbPath string, docID int, mediaURLPrefix string) (*DocumentResult, error) {
	conn, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	meta := readCryptoMeta(conn)
	cols := tableColumns(conn, "Document")
	selSub := "''"
	if cols["Subtitle"] {
		selSub = "COALESCE(Subtitle, '')"
	}
	selCtx := "''"
	if cols["ContextTitle"] {
		selCtx = "COALESCE(ContextTitle, '')"
	}
	selCls := "''"
	if cols["Class"] {
		selCls = "COALESCE(CAST(Class AS TEXT), '')"
	}

	var id int
	var meps sql.NullInt64
	var cls, title, subtitle, ctx string
	var content []byte
	err = conn.QueryRow(fmt.Sprintf(
		`SELECT DocumentId, MepsDocumentId, %s, COALESCE(Title, ''), %s, %s, Content FROM Document WHERE DocumentId = ?`,
		selCls, selSub, selCtx,
	), docID).Scan(&id, &meps, &cls, &title, &subtitle, &ctx, &content)
	if err != nil {
		return nil, fmt.Errorf("document %d not found: %w", docID, err)
	}

	_, html := DecodeContentBlob(content, meta.LangIdx, meta.Symbol, meta.Year, meta.IssueTag)
	html = rewriteMediaURLs(html, mediaURLPrefix)

	footnotes := map[string]string{}
	if tableExists(conn, "Footnote") {
		fnRows, err := conn.Query(`SELECT FootnoteIndex, Content FROM Footnote WHERE DocumentId = ? ORDER BY FootnoteIndex ASC`, docID)
		if err == nil {
			defer fnRows.Close()
			for fnRows.Next() {
				var fnIdx int
				var fnBlob []byte
				if err := fnRows.Scan(&fnIdx, &fnBlob); err == nil {
					_, fnHTML := DecodeContentBlob(fnBlob, meta.LangIdx, meta.Symbol, meta.Year, meta.IssueTag)
					footnotes[strconv.Itoa(fnIdx)] = rewriteMediaURLs(fnHTML, mediaURLPrefix)
				}
			}
		}
	}

	var allIDs []int
	if rows, err := conn.Query(`SELECT DocumentId FROM Document ORDER BY DocumentId ASC`); err == nil {
		defer rows.Close()
		for rows.Next() {
			var did int
			if err := rows.Scan(&did); err == nil {
				allIDs = append(allIDs, did)
			}
		}
	}

	var prevID, nextID *int
	for idx, did := range allIDs {
		if did == docID {
			if idx > 0 {
				v := allIDs[idx-1]
				prevID = &v
			}
			if idx < len(allIDs)-1 {
				v := allIDs[idx+1]
				nextID = &v
			}
			break
		}
	}

	var mepsPtr *int
	if meps.Valid {
		v := int(meps.Int64)
		mepsPtr = &v
	}
	if title == "" {
		title = fmt.Sprintf("Document %d", id)
	}

	return &DocumentResult{
		DocumentID:     id,
		MepsDocumentID: mepsPtr,
		Class:          cls,
		Title:          title,
		Subtitle:       subtitle,
		ContextTitle:   ctx,
		HTML:           html,
		Footnotes:      footnotes,
		PrevDocID:      prevID,
		NextDocID:      nextID,
	}, nil
}

// GetDatedText extracts the Daily Text entry for targetDate from an `es{YY}` SQLite DB.
func GetDatedText(dbPath string, targetDate time.Time, mediaURLPrefix string) (*DatedTextResult, error) {
	conn, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	if !tableExists(conn, "DatedText") {
		return nil, errors.New("DatedText table not found")
	}
	meta := readCryptoMeta(conn)
	dateInt, _ := strconv.Atoi(targetDate.Format("20060102"))

	var docID, firstOff, lastOff int
	var caption sql.NullString
	var content []byte
	err = conn.QueryRow(
		`SELECT DocumentId, Caption, FirstDateOffset, LastDateOffset, Content
		 FROM DatedText
		 WHERE FirstDateOffset <= ? AND LastDateOffset >= ?
		 ORDER BY FirstDateOffset DESC LIMIT 1`,
		dateInt, dateInt,
	).Scan(&docID, &caption, &firstOff, &lastOff, &content)
	if err != nil {
		return nil, err
	}

	_, html := DecodeContentBlob(content, meta.LangIdx, meta.Symbol, meta.Year, meta.IssueTag)
	html = rewriteMediaURLs(html, mediaURLPrefix)
	return &DatedTextResult{
		DocumentID:      docID,
		Caption:         caption.String,
		FirstDateOffset: firstOff,
		LastDateOffset:  lastOff,
		HTML:            html,
	}, nil
}

// GetBibleBooks lists all 66 books from a Bible JWPUB SQLite database.
func GetBibleBooks(dbPath string) ([]BibleBook, error) {
	conn, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	if !tableExists(conn, "BibleBook") || !tableExists(conn, "BibleChapter") {
		return nil, nil
	}

	counts := map[int]int{}
	if rows, err := conn.Query(`SELECT BookNumber, COUNT(*) FROM BibleChapter GROUP BY BookNumber`); err == nil {
		defer rows.Close()
		for rows.Next() {
			var bnum, cnt int
			if err := rows.Scan(&bnum, &cnt); err == nil {
				counts[bnum] = cnt
			}
		}
	}

	rows, err := conn.Query(`SELECT BibleBookId, BookDocumentId, IntroDocumentId, OutlineDocumentId, COALESCE(BookDisplayTitle, ''), COALESCE(ChapterDisplayTitle, '') FROM BibleBook ORDER BY BibleBookId ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var books []BibleBook
	for rows.Next() {
		var bnum int
		var bookDoc, introDoc, outDoc sql.NullInt64
		var bookTitle, chTitle string
		if err := rows.Scan(&bnum, &bookDoc, &introDoc, &outDoc, &bookTitle, &chTitle); err != nil {
			continue
		}
		if bookTitle == "" {
			bookTitle = chTitle
		}
		if chTitle == "" {
			chTitle = bookTitle
		}
		books = append(books, BibleBook{
			BookNumber:   bnum,
			DisplayTitle: bookTitle,
			ChapterTitle: chTitle,
			ChapterCount: counts[bnum],
			IntroDocID:   nullIntPtr(introDoc),
			OutlineDocID: nullIntPtr(outDoc),
			BookDocID:    nullIntPtr(bookDoc),
		})
	}
	return books, nil
}

// GetBibleChapter decodes a full BibleChapter with footnotes and prev/next navigation.
func GetBibleChapter(dbPath string, bookNum, chapterNum int, mediaURLPrefix string) (*BibleChapterResult, error) {
	conn, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	meta := readCryptoMeta(conn)

	var bookTitle, chTitle string
	var introDoc sql.NullInt64
	if err := conn.QueryRow(
		`SELECT COALESCE(BookDisplayTitle, ''), COALESCE(ChapterDisplayTitle, ''), IntroDocumentId FROM BibleBook WHERE BibleBookId = ? LIMIT 1`,
		bookNum,
	).Scan(&bookTitle, &chTitle, &introDoc); err != nil {
		return nil, fmt.Errorf("bible book %d not found: %w", bookNum, err)
	}

	var preContent, content, postContent []byte
	var firstFn, lastFn sql.NullInt64
	if err := conn.QueryRow(
		`SELECT PreContent, Content, PostContent, FirstFootnoteId, LastFootnoteId FROM BibleChapter WHERE BookNumber = ? AND ChapterNumber = ? LIMIT 1`,
		bookNum, chapterNum,
	).Scan(&preContent, &content, &postContent, &firstFn, &lastFn); err != nil {
		return nil, fmt.Errorf("bible chapter %d:%d not found: %w", bookNum, chapterNum, err)
	}

	var totalChapters int
	_ = conn.QueryRow(`SELECT COUNT(*) FROM BibleChapter WHERE BookNumber = ?`, bookNum).Scan(&totalChapters)

	var parts []string
	for _, blob := range [][]byte{preContent, content, postContent} {
		if len(blob) == 0 {
			continue
		}
		_, decoded := DecodeContentBlob(blob, meta.LangIdx, meta.Symbol, meta.Year, meta.IssueTag)
		if decoded != "" {
			parts = append(parts, rewriteMediaURLs(decoded, mediaURLPrefix))
		}
	}

	footnotes := map[string]string{}
	if firstFn.Valid && lastFn.Valid && tableExists(conn, "Footnote") {
		if rows, err := conn.Query(`SELECT FootnoteIndex, Content FROM Footnote WHERE FootnoteId BETWEEN ? AND ? ORDER BY FootnoteId ASC`, firstFn.Int64, lastFn.Int64); err == nil {
			defer rows.Close()
			for rows.Next() {
				var idx int
				var blob []byte
				if err := rows.Scan(&idx, &blob); err == nil {
					_, h := DecodeContentBlob(blob, meta.LangIdx, meta.Symbol, meta.Year, meta.IssueTag)
					footnotes[strconv.Itoa(idx)] = rewriteMediaURLs(h, mediaURLPrefix)
				}
			}
		}
	}

	var prevCh, nextCh map[string]int
	if chapterNum > 1 {
		prevCh = map[string]int{"book": bookNum, "chapter": chapterNum - 1}
	} else if bookNum > 1 {
		var prevMax sql.NullInt64
		_ = conn.QueryRow(`SELECT MAX(ChapterNumber) FROM BibleChapter WHERE BookNumber = ?`, bookNum-1).Scan(&prevMax)
		if prevMax.Valid && prevMax.Int64 > 0 {
			prevCh = map[string]int{"book": bookNum - 1, "chapter": int(prevMax.Int64)}
		}
	}
	if chapterNum < totalChapters {
		nextCh = map[string]int{"book": bookNum, "chapter": chapterNum + 1}
	} else if bookNum < 66 {
		var one int
		if err := conn.QueryRow(`SELECT 1 FROM BibleChapter WHERE BookNumber = ? AND ChapterNumber = 1`, bookNum+1).Scan(&one); err == nil {
			nextCh = map[string]int{"book": bookNum + 1, "chapter": 1}
		}
	}

	if bookTitle == "" {
		bookTitle = chTitle
	}
	if chTitle == "" {
		chTitle = bookTitle
	}

	return &BibleChapterResult{
		Book:          bookNum,
		Chapter:       chapterNum,
		BookTitle:     bookTitle,
		ChapterTitle:  chTitle,
		TotalChapters: totalChapters,
		IntroDocID:    nullIntPtr(introDoc),
		HTML:          strings.Join(parts, "\n"),
		Footnotes:     footnotes,
		Marginals:     loadChapterMarginals(conn, meta, bookNum, chapterNum),
		PrevChapter:   prevCh,
		NextChapter:   nextCh,
	}, nil
}

func loadChapterMarginals(conn *sql.DB, meta pubCryptoMeta, bookNum, chapterNum int) map[string][]MarginalRef {
	out := map[string][]MarginalRef{}
	if !tableExists(conn, "BibleCitation") {
		return out
	}
	var firstCit, lastCit sql.NullInt64
	if err := conn.QueryRow(
		`SELECT FirstBibleCitationId, LastBibleCitationId FROM BibleChapter WHERE BookNumber = ? AND ChapterNumber = ? LIMIT 1`,
		bookNum, chapterNum,
	).Scan(&firstCit, &lastCit); err != nil || !firstCit.Valid || !lastCit.Valid {
		return out
	}

	type citItem struct {
		block int
		lo    int
		hi    int
	}
	var cits []citItem
	needed := map[int]bool{}
	rows, err := conn.Query(
		`SELECT BlockNumber, FirstBibleVerseId, LastBibleVerseId FROM BibleCitation
		 WHERE BibleCitationId BETWEEN ? AND ? ORDER BY BlockNumber ASC, ElementNumber ASC`,
		firstCit.Int64, lastCit.Int64,
	)
	if err != nil {
		return out
	}
	for rows.Next() {
		var blk, lo, hi sql.NullInt64
		if err := rows.Scan(&blk, &lo, &hi); err == nil && blk.Valid && lo.Valid {
			loV := int(lo.Int64)
			hiV := loV
			if hi.Valid {
				hiV = int(hi.Int64)
			}
			if hiV > loV+7 {
				hiV = loV + 7
			}
			cits = append(cits, citItem{block: int(blk.Int64), lo: loV, hi: hiV})
			for vid := loV; vid <= hiV; vid++ {
				needed[vid] = true
			}
		}
	}
	rows.Close()
	if len(needed) == 0 {
		return out
	}

	vcache := decodeVerseBatch(conn, meta, needed)
	bookTitles := loadBookTitlesMap(conn)

	for _, cr := range cits {
		var entries []BibleVerse
		for vid := cr.lo; vid <= cr.hi; vid++ {
			if v, ok := vcache[vid]; ok {
				entries = append(entries, v)
			}
		}
		if len(entries) == 0 {
			continue
		}
		first := entries[0]
		last := entries[len(entries)-1]
		bname := bookTitles[first.Book]
		if bname == "" {
			bname = fmt.Sprintf("Book %d", first.Book)
		}
		lbl := fmt.Sprintf("%s %d:%d", bname, first.Chapter, first.Verse)
		if first.Verse != last.Verse {
			lbl = fmt.Sprintf("%s %d:%d–%d", bname, first.Chapter, first.Verse, last.Verse)
		}
		k := strconv.Itoa(cr.block)
		out[k] = append(out[k], MarginalRef{
			Book:       first.Book,
			Chapter:    first.Chapter,
			VerseStart: first.Verse,
			VerseEnd:   last.Verse,
			Label:      lbl,
			Verses:     entries,
		})
	}
	return out
}

func loadBookTitlesMap(conn *sql.DB) map[int]string {
	m := map[int]string{}
	rows, err := conn.Query(`SELECT BibleBookId, COALESCE(BookDisplayTitle,''), COALESCE(ChapterDisplayTitle,'') FROM BibleBook`)
	if err != nil {
		return m
	}
	defer rows.Close()
	for rows.Next() {
		var id int
		var bt, ct string
		if err := rows.Scan(&id, &bt, &ct); err == nil {
			if ct != "" {
				m[id] = ct
			} else {
				m[id] = bt
			}
		}
	}
	return m
}

func decodeVerseBatch(conn *sql.DB, meta pubCryptoMeta, ids map[int]bool) map[int]BibleVerse {
	out := map[int]BibleVerse{}
	if len(ids) == 0 {
		return out
	}
	ph := make([]string, 0, len(ids))
	args := make([]interface{}, 0, len(ids))
	for id := range ids {
		ph = append(ph, "?")
		args = append(args, id)
	}
	rows, err := conn.Query(fmt.Sprintf(`SELECT BibleVerseId, Content FROM BibleVerse WHERE BibleVerseId IN (%s)`, strings.Join(ph, ",")), args...)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var vid int
		var blob []byte
		if err := rows.Scan(&vid, &blob); err != nil {
			continue
		}
		_, vh := DecodeContentBlob(blob, meta.LangIdx, meta.Symbol, meta.Year, meta.IssueTag)
		m := verseIDRe.FindStringSubmatch(vh)
		if len(m) >= 4 {
			b, _ := strconv.Atoi(m[1])
			c, _ := strconv.Atoi(m[2])
			v, _ := strconv.Atoi(m[3])
			out[vid] = BibleVerse{VerseID: vid, Book: b, Chapter: c, Verse: v, HTML: vh}
		}
	}
	return out
}

// FindWeekDocument locates the meeting article for targetDate inside an `mwb` or `w` publication DB.
func FindWeekDocument(dbPath string, targetDate time.Time) *WeekDocumentInfo {
	conn, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil
	}
	defer conn.Close()
	if !tableExists(conn, "DatedText") || !tableExists(conn, "Document") {
		return nil
	}
	meta := readCryptoMeta(conn)
	dateInt, _ := strconv.Atoi(targetDate.Format("20060102"))

	var docID sql.NullInt64
	var firstOff, lastOff int
	var content []byte
	err = conn.QueryRow(
		`SELECT DocumentId, FirstDateOffset, LastDateOffset, Content
		 FROM DatedText
		 WHERE FirstDateOffset <= ? AND LastDateOffset >= ?
		 ORDER BY FirstDateOffset DESC LIMIT 1`,
		dateInt, dateInt,
	).Scan(&docID, &firstOff, &lastOff, &content)
	if err != nil {
		return nil
	}

	_, dtHTML := DecodeContentBlob(content, meta.LangIdx, meta.Symbol, meta.Year, meta.IssueTag)
	if m := mepsDocLinkRe.FindStringSubmatch(dtHTML); len(m) >= 2 {
		if mepsID, err := strconv.Atoi(m[1]); err == nil {
			var tid int
			var title, ctx sql.NullString
			if err := conn.QueryRow(
				`SELECT DocumentId, Title, ContextTitle FROM Document WHERE MepsDocumentId = ? LIMIT 1`, mepsID,
			).Scan(&tid, &title, &ctx); err == nil {
				return &WeekDocumentInfo{
					DocumentID:   tid,
					Title:        title.String,
					ContextTitle: ctx.String,
					FirstDate:    firstOff,
					LastDate:     lastOff,
				}
			}
		}
	}

	if docID.Valid {
		var tid int
		var title, ctx sql.NullString
		if err := conn.QueryRow(
			`SELECT DocumentId, Title, ContextTitle FROM Document WHERE DocumentId = ? LIMIT 1`, docID.Int64,
		).Scan(&tid, &title, &ctx); err == nil {
			return &WeekDocumentInfo{
				DocumentID:   tid,
				Title:        title.String,
				ContextTitle: ctx.String,
				FirstDate:    firstOff,
				LastDate:     lastOff,
			}
		}
	}
	return nil
}

// FindDocumentByMepsID locates and decodes a Document by MepsDocumentId (schema-safe).
func FindDocumentByMepsID(dbPath string, mepsDocID int, mediaURLPrefix string) (*DocumentResult, error) {
	conn, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
	if !tableExists(conn, "Document") {
		conn.Close()
		return nil, nil
	}
	cols := tableColumns(conn, "Document")
	if !cols["MepsDocumentId"] {
		conn.Close()
		return nil, nil
	}

	var docID int
	var chNum sql.NullInt64
	if cols["ChapterNumber"] {
		err = conn.QueryRow(`SELECT DocumentId, ChapterNumber FROM Document WHERE MepsDocumentId = ? LIMIT 1`, mepsDocID).Scan(&docID, &chNum)
	} else {
		err = conn.QueryRow(`SELECT DocumentId FROM Document WHERE MepsDocumentId = ? LIMIT 1`, mepsDocID).Scan(&docID)
	}
	conn.Close()
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	doc, err := GetDocument(dbPath, docID, mediaURLPrefix)
	if err != nil {
		return nil, err
	}
	doc.ChapterNumber = nullIntPtr(chNum)
	return doc, nil
}

// GetBibleVerseStudyData extracts all 3 study blocks for a clicked Bible verse:
// 1) nwtsty Study Notes (VerseCommentary) + Footnotes + Parallel BibleCitations
// 2) Research Guide (`rsg`) entries for this specific verse
// 3) Research Guide (`rsg`) entries for the entire chapter
func GetBibleVerseStudyData(
	bibleDBPath string,
	bookNum, chapterNum, verseNum int,
	bibleMediaPrefix string,
	rsgDBPath string,
) (*BibleVerseStudyData, error) {
	conn, err := sql.Open("sqlite", bibleDBPath)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	meta := readCryptoMeta(conn)
	var bTitle, cTitle string
	_ = conn.QueryRow(`SELECT COALESCE(BookDisplayTitle,''), COALESCE(ChapterDisplayTitle,'') FROM BibleBook WHERE BibleBookId = ? LIMIT 1`, bookNum).Scan(&bTitle, &cTitle)
	bookName := cTitle
	if bookName == "" {
		bookName = bTitle
	}
	if bookName == "" {
		bookName = fmt.Sprintf("Book %d", bookNum)
	}

	var firstVid, lastVid int
	if err := conn.QueryRow(
		`SELECT FirstVerseId, LastVerseId FROM BibleChapter WHERE BookNumber = ? AND ChapterNumber = ? LIMIT 1`,
		bookNum, chapterNum,
	).Scan(&firstVid, &lastVid); err != nil {
		return nil, fmt.Errorf("chapter %d:%d not found", bookNum, chapterNum)
	}

	targetVid := -1
	verseHTML := ""
	vidToVnum := map[int]int{}
	vrows, err := conn.Query(
		`SELECT BibleVerseId, Content FROM BibleVerse WHERE BibleVerseId BETWEEN ? AND ? ORDER BY BibleVerseId ASC`,
		firstVid, lastVid,
	)
	if err != nil {
		return nil, err
	}
	for vrows.Next() {
		var vid int
		var blob []byte
		if err := vrows.Scan(&vid, &blob); err != nil {
			continue
		}
		_, vh := DecodeContentBlob(blob, meta.LangIdx, meta.Symbol, meta.Year, meta.IssueTag)
		m := verseIDRe.FindStringSubmatch(vh)
		if len(m) >= 4 {
			vn, _ := strconv.Atoi(m[3])
			vidToVnum[vid] = vn
			if vn == verseNum {
				targetVid = vid
				verseHTML = vh
			}
		}
	}
	vrows.Close()
	if targetVid < 0 {
		return nil, fmt.Errorf("verse %d:%d:%d not found", bookNum, chapterNum, verseNum)
	}

	// 1a. Study Notes from nwtsty VerseCommentary
	studyNotes := []StudyNoteEntry{}
	if tableExists(conn, "VerseCommentary") && tableExists(conn, "VerseCommentaryMap") {
		if rows, err := conn.Query(`
			SELECT vc.VerseCommentaryId, COALESCE(vc.Label,''), vc.Content
			FROM VerseCommentaryMap vcm
			JOIN VerseCommentary vc ON vc.VerseCommentaryId = vcm.VerseCommentaryId
			WHERE vcm.BibleVerseId = ?
			ORDER BY vc.VerseCommentaryId ASC`, targetVid); err == nil {
			for rows.Next() {
				var id int
				var lbl string
				var blob []byte
				if err := rows.Scan(&id, &lbl, &blob); err == nil {
					_, h := DecodeContentBlob(blob, meta.LangIdx, meta.Symbol, meta.Year, meta.IssueTag)
					studyNotes = append(studyNotes, StudyNoteEntry{
						ID:    id,
						Label: lbl,
						HTML:  rewriteMediaURLs(h, bibleMediaPrefix),
					})
				}
			}
			rows.Close()
		}
	}

	// 1b. Footnotes for this verse
	footnotes := []string{}
	if tableExists(conn, "Footnote") {
		if rows, err := conn.Query(`SELECT Content FROM Footnote WHERE BibleVerseId = ? ORDER BY FootnoteId ASC`, targetVid); err == nil {
			for rows.Next() {
				var blob []byte
				if err := rows.Scan(&blob); err == nil {
					_, h := DecodeContentBlob(blob, meta.LangIdx, meta.Symbol, meta.Year, meta.IssueTag)
					if h != "" {
						footnotes = append(footnotes, rewriteMediaURLs(h, bibleMediaPrefix))
					}
				}
			}
			rows.Close()
		}
	}

	// 1c. Parallel BibleCitations for this verse
	parallelRefs := []MarginalRef{}
	if tableExists(conn, "BibleCitation") {
		type citSpan struct{ lo, hi int }
		var spans []citSpan
		needed := map[int]bool{}
		if rows, err := conn.Query(`
			SELECT FirstBibleVerseId, LastBibleVerseId FROM BibleCitation
			WHERE BibleVerseId = ? AND FirstBibleVerseId IS NOT NULL
			ORDER BY BlockNumber ASC, ElementNumber ASC LIMIT 25`, targetVid); err == nil {
			for rows.Next() {
				var lo, hi sql.NullInt64
				if err := rows.Scan(&lo, &hi); err == nil && lo.Valid {
					loV := int(lo.Int64)
					hiV := loV
					if hi.Valid {
						hiV = int(hi.Int64)
					}
					if hiV > loV+4 {
						hiV = loV + 4
					}
					spans = append(spans, citSpan{loV, hiV})
					for vid := loV; vid <= hiV; vid++ {
						needed[vid] = true
					}
				}
			}
			rows.Close()
		}
		vcache := decodeVerseBatch(conn, meta, needed)
		bookTitles := loadBookTitlesMap(conn)
		seenLbl := map[string]bool{}
		for _, sp := range spans {
			var entries []BibleVerse
			for vid := sp.lo; vid <= sp.hi; vid++ {
				if v, ok := vcache[vid]; ok {
					entries = append(entries, v)
				}
			}
			if len(entries) == 0 {
				continue
			}
			first, last := entries[0], entries[len(entries)-1]
			bname := bookTitles[first.Book]
			if bname == "" {
				bname = fmt.Sprintf("Book %d", first.Book)
			}
			lbl := fmt.Sprintf("%s %d:%d", bname, first.Chapter, first.Verse)
			if first.Verse != last.Verse {
				lbl = fmt.Sprintf("%s %d:%d–%d", bname, first.Chapter, first.Verse, last.Verse)
			}
			if seenLbl[lbl] {
				continue
			}
			seenLbl[lbl] = true
			parallelRefs = append(parallelRefs, MarginalRef{
				Book:       first.Book,
				Chapter:    first.Chapter,
				VerseStart: first.Verse,
				VerseEnd:   last.Verse,
				Label:      lbl,
				Verses:     entries,
			})
		}
	}

	// 2 & 3. Research Guide (`rsg`) — Current Verse AND Whole Chapter
	rsgVerse := []RsgEntry{}
	rsgChapter := []RsgEntry{}
	if rsgDBPath != "" {
		if fi, err := os.Stat(rsgDBPath); err == nil && !fi.IsDir() {
			if rconn, err := sql.Open("sqlite", rsgDBPath); err == nil {
				defer rconn.Close()
				rmeta := readCryptoMeta(rconn)
				if tableExists(rconn, "VerseCommentary") && tableExists(rconn, "VerseCommentaryMap") {
					// Exact verse
					if rows, err := rconn.Query(`
						SELECT vc.Content FROM VerseCommentaryMap vcm
						JOIN VerseCommentary vc ON vc.VerseCommentaryId = vcm.VerseCommentaryId
						WHERE vcm.BibleVerseId = ?
						ORDER BY vc.VerseCommentaryId ASC`, targetVid); err == nil {
						for rows.Next() {
							var blob []byte
							if err := rows.Scan(&blob); err == nil {
								_, h := DecodeContentBlob(blob, rmeta.LangIdx, rmeta.Symbol, rmeta.Year, rmeta.IssueTag)
								rsgVerse = append(rsgVerse, RsgEntry{
									Verse: verseNum,
									Label: fmt.Sprintf("%d:%d", chapterNum, verseNum),
									HTML:  h,
								})
							}
						}
						rows.Close()
					}
					// Whole chapter
					if rows, err := rconn.Query(`
						SELECT vcm.BibleVerseId, vc.Content FROM VerseCommentaryMap vcm
						JOIN VerseCommentary vc ON vc.VerseCommentaryId = vcm.VerseCommentaryId
						WHERE vcm.BibleVerseId BETWEEN ? AND ?
						ORDER BY vcm.BibleVerseId ASC, vc.VerseCommentaryId ASC`, firstVid, lastVid); err == nil {
						for rows.Next() {
							var vid int
							var blob []byte
							if err := rows.Scan(&vid, &blob); err == nil {
								_, h := DecodeContentBlob(blob, rmeta.LangIdx, rmeta.Symbol, rmeta.Year, rmeta.IssueTag)
								vn := vidToVnum[vid]
								lbl := strconv.Itoa(chapterNum)
								if vn > 0 {
									lbl = fmt.Sprintf("%d:%d", chapterNum, vn)
								}
								rsgChapter = append(rsgChapter, RsgEntry{
									Verse: vn,
									Label: lbl,
									HTML:  h,
								})
							}
						}
						rows.Close()
					}
				}
			}
		}
	}

	return &BibleVerseStudyData{
		Book:              bookNum,
		Chapter:           chapterNum,
		Verse:             verseNum,
		BibleVerseID:      targetVid,
		BookTitle:         bookName,
		Reference:         fmt.Sprintf("%s %d:%d", bookName, chapterNum, verseNum),
		VerseHTML:         verseHTML,
		StudyNotes:        studyNotes,
		Footnotes:         footnotes,
		ParallelRefs:      parallelRefs,
		RsgVerseEntries:   rsgVerse,
		RsgChapterEntries: rsgChapter,
	}, nil
}

// GetBibleVerses extracts exact verse HTML items for a verse or range.
func GetBibleVerses(dbPath string, bookNum, chapterNum int, verseStart, verseEnd *int) (string, []BibleVerse, error) {
	conn, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return "", nil, err
	}
	defer conn.Close()

	meta := readCryptoMeta(conn)
	var bTitle, cTitle string
	_ = conn.QueryRow(`SELECT COALESCE(BookDisplayTitle,''), COALESCE(ChapterDisplayTitle,'') FROM BibleBook WHERE BibleBookId = ? LIMIT 1`, bookNum).Scan(&bTitle, &cTitle)
	bookName := cTitle
	if bookName == "" {
		bookName = bTitle
	}

	var firstVid, lastVid int
	if err := conn.QueryRow(`SELECT FirstVerseId, LastVerseId FROM BibleChapter WHERE BookNumber = ? AND ChapterNumber = ? LIMIT 1`, bookNum, chapterNum).Scan(&firstVid, &lastVid); err != nil {
		return bookName, nil, err
	}

	rows, err := conn.Query(`SELECT BibleVerseId, Content FROM BibleVerse WHERE BibleVerseId BETWEEN ? AND ? ORDER BY BibleVerseId ASC`, firstVid, lastVid)
	if err != nil {
		return bookName, nil, err
	}
	defer rows.Close()

	var out []BibleVerse
	for rows.Next() {
		var vid int
		var blob []byte
		if err := rows.Scan(&vid, &blob); err != nil {
			continue
		}
		_, vhtml := DecodeContentBlob(blob, meta.LangIdx, meta.Symbol, meta.Year, meta.IssueTag)
		m := verseIDRe.FindStringSubmatch(vhtml)
		if len(m) < 4 {
			continue
		}
		vnum, _ := strconv.Atoi(m[3])
		if verseStart != nil {
			hi := *verseStart
			if verseEnd != nil {
				hi = *verseEnd
			}
			if vnum < *verseStart || vnum > hi {
				continue
			}
		}
		out = append(out, BibleVerse{
			VerseID: vid,
			Book:    bookNum,
			Chapter: chapterNum,
			Verse:   vnum,
			HTML:    vhtml,
		})
	}
	return bookName, out, nil
}

func nullIntPtr(n sql.NullInt64) *int {
	if !n.Valid {
		return nil
	}
	v := int(n.Int64)
	return &v
}

// ==================== Meeting / Document Multimedia & Yeartext ====================

// DocumentImageItem represents an image embedded in or linked to a JWPUB document.
type DocumentImageItem struct {
	ID           string `json:"id"`
	MultimediaID int    `json:"multimedia_id,omitempty"`
	FilePath     string `json:"file_path"`
	URL          string `json:"url"`
	Label        string `json:"label"`
	Caption      string `json:"caption"`
	Width        int    `json:"width,omitempty"`
	Height       int    `json:"height,omitempty"`
	CategoryType int    `json:"category_type,omitempty"`
}

// DocumentMediaRef represents a video, audio, or song referenced by a JWPUB document.
type DocumentMediaRef struct {
	KeySymbol      string `json:"key_symbol,omitempty"`
	IssueTagNumber int    `json:"issue_tag,omitempty"`
	Track          int    `json:"track,omitempty"`
	MepsDocumentID int    `json:"meps_document_id,omitempty"`
	Lank           string `json:"lank,omitempty"`
	MimeType       string `json:"mime_type,omitempty"`
	Label          string `json:"label,omitempty"`
	Caption        string `json:"caption,omitempty"`
	IsSong         bool   `json:"is_song"`
	SongNumber     int    `json:"song_number,omitempty"`
	SourceHref     string `json:"source_href,omitempty"`
}

// DocumentMediaResult bundles all images and media references for a JWPUB document.
type DocumentMediaResult struct {
	DocumentID int                 `json:"document_id"`
	Title      string              `json:"title"`
	Images     []DocumentImageItem `json:"images"`
	MediaRefs  []DocumentMediaRef  `json:"media_refs"`
}

var (
	htmlImgRe      = regexp.MustCompile(`(?is)<img[^>]+src="([^"]+)"[^>]*>`)
	htmlAltRe      = regexp.MustCompile(`(?is)\balt="([^"]*)"`)
	htmlDataVidRe  = regexp.MustCompile(`(?is)data-video="([^"]+)"`)
	htmlFinderRe   = regexp.MustCompile(`(?is)(?:https?://)?(?:www\.)?jw\.org/finder\?([^"'\s<>]+)`)
	htmlSongHrefRe = regexp.MustCompile(`(?i)jwpub://p/[^:/]+:(11020168\d\d|11020169\d\d)(?:/[^"'\s<>]*)?`)
	yeartextPRe    = regexp.MustCompile(`(?is)<p[^>]*class="[^"]*\bsn\b[^"]*"[^>]*>(.*?)</p>`)
	yeartextCiteRe = regexp.MustCompile(`(?is)<a[^>]*href="jwpub://b/[^"]+"[^>]*>(.*?)</a>`)
	htmlStripTagRe = regexp.MustCompile(`(?s)<[^>]+>`)
)

// GetDocumentMediaAssets extracts all images (from DocumentMultimedia + HTML) and all
// referenced videos/songs/audio from a JWPUB document in meeting order.
func GetDocumentMediaAssets(dbPath string, docID int, mediaURLPrefix string) (*DocumentMediaResult, error) {
	conn, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	var docTitle string
	_ = conn.QueryRow(`SELECT COALESCE(Title, '') FROM Document WHERE DocumentId = ? LIMIT 1`, docID).Scan(&docTitle)

	res := &DocumentMediaResult{
		DocumentID: docID,
		Title:      docTitle,
		Images:     []DocumentImageItem{},
		MediaRefs:  []DocumentMediaRef{},
	}

	prefix := strings.TrimRight(mediaURLPrefix, "/")
	seenImg := map[string]bool{}
	seenRef := map[string]bool{}

	addRef := func(ref DocumentMediaRef) {
		key := fmt.Sprintf("%s|%d|%d|%d|%s",
			strings.ToLower(strings.TrimSpace(ref.KeySymbol)),
			ref.IssueTagNumber, ref.Track, ref.MepsDocumentID, strings.ToLower(strings.TrimSpace(ref.Lank)))
		if key == "|0|0|0|" || seenRef[key] {
			return
		}
		seenRef[key] = true
		res.MediaRefs = append(res.MediaRefs, ref)
	}

	// 1. Read structured DocumentMultimedia + Multimedia rows
	dmCols := tableColumns(conn, "DocumentMultimedia")
	mmCols := tableColumns(conn, "Multimedia")
	if len(dmCols) > 0 && len(mmCols) > 0 {
		selCol := func(col, def string) string {
			if mmCols[col] {
				return fmt.Sprintf("COALESCE(m.%s, %s)", col, def)
			}
			return def
		}
		q := fmt.Sprintf(`
			SELECT m.MultimediaId,
			       %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s
			FROM DocumentMultimedia dm
			JOIN Multimedia m ON m.MultimediaId = dm.MultimediaId
			WHERE dm.DocumentId = ?
			ORDER BY dm.DocumentMultimediaId ASC`,
			selCol("MajorType", "0"),
			selCol("MinorType", "0"),
			selCol("MimeType", "''"),
			selCol("FilePath", "''"),
			selCol("Label", "''"),
			selCol("Caption", "''"),
			selCol("Width", "0"),
			selCol("Height", "0"),
			selCol("CategoryType", "0"),
			selCol("KeySymbol", "''"),
			selCol("Track", "0"),
			selCol("IssueTagNumber", "0"),
		)
		var hasMepsDoc bool = mmCols["MepsDocumentId"]
		if hasMepsDoc {
			q = strings.Replace(q, "FROM DocumentMultimedia dm", ", COALESCE(m.MepsDocumentId, 0) FROM DocumentMultimedia dm", 1)
		}

		var rawImages []DocumentImageItem
		if rows, qerr := conn.Query(q, docID); qerr == nil {
			for rows.Next() {
				var mmID, majorType, minorType, width, height, catType, track, issueTag, mepsDocID int
				var mimeType, filePath, label, caption, keySym string
				var scanErr error
				if hasMepsDoc {
					scanErr = rows.Scan(&mmID, &majorType, &minorType, &mimeType, &filePath, &label, &caption, &width, &height, &catType, &keySym, &track, &issueTag, &mepsDocID)
				} else {
					scanErr = rows.Scan(&mmID, &majorType, &minorType, &mimeType, &filePath, &label, &caption, &width, &height, &catType, &keySym, &track, &issueTag)
				}
				if scanErr != nil {
					continue
				}
				mimeLower := strings.ToLower(mimeType)
				isImg := majorType == 1 || strings.HasPrefix(mimeLower, "image/")
				isMedia := majorType == 2 || majorType == 3 || strings.HasPrefix(mimeLower, "video/") || strings.HasPrefix(mimeLower, "audio/")

				if isImg && filePath != "" {
					cleanPath := strings.TrimLeft(filepath.ToSlash(filePath), "/")
					rawImages = append(rawImages, DocumentImageItem{
						ID:           fmt.Sprintf("mm-%d", mmID),
						MultimediaID: mmID,
						FilePath:     cleanPath,
						URL:          prefix + "/" + cleanPath,
						Label:        strings.TrimSpace(label),
						Caption:      strings.TrimSpace(caption),
						Width:        width,
						Height:       height,
						CategoryType: catType,
					})
				} else if isMedia || keySym != "" {
					ksLower := strings.ToLower(strings.TrimSpace(keySym))
					isSong := ksLower == "sjjm" || ksLower == "sjj" || ksLower == "sjjc" || ksLower == "sjji"
					songNum := 0
					if isSong && track > 0 {
						songNum = track
					}
					addRef(DocumentMediaRef{
						KeySymbol:      strings.TrimSpace(keySym),
						IssueTagNumber: issueTag,
						Track:          track,
						MepsDocumentID: mepsDocID,
						MimeType:       mimeType,
						Label:          strings.TrimSpace(label),
						Caption:        strings.TrimSpace(caption),
						IsSong:         isSong,
						SongNumber:     songNum,
					})
				}
			}
			rows.Close()
		}

		// Filter out CategoryType==9 square TOC thumbnails if full content images exist
		hasFullContent := false
		for _, img := range rawImages {
			if img.CategoryType != 9 && img.CategoryType != 15 {
				hasFullContent = true
				break
			}
		}
		for _, img := range rawImages {
			if hasFullContent && (img.CategoryType == 9 || img.CategoryType == 15) {
				continue
			}
			if seenImg[img.FilePath] {
				continue
			}
			seenImg[img.FilePath] = true
			res.Images = append(res.Images, img)
		}
	}

	// 2. Scan decoded document HTML for any supplemental images, data-video, finder links, or songs
	if doc, derr := GetDocument(dbPath, docID, mediaURLPrefix); derr == nil && doc.HTML != "" {
		if res.Title == "" {
			res.Title = doc.Title
		}
		for i, m := range htmlImgRe.FindAllStringSubmatch(doc.HTML, -1) {
			src := strings.TrimSpace(html.UnescapeString(m[1]))
			if src == "" {
				continue
			}
			rel := strings.TrimPrefix(src, prefix+"/")
			rel = strings.TrimLeft(rel, "/")
			if seenImg[rel] || seenImg[src] {
				continue
			}
			seenImg[rel] = true
			seenImg[src] = true
			alt := ""
			if am := htmlAltRe.FindStringSubmatch(m[0]); len(am) >= 2 {
				alt = strings.TrimSpace(html.UnescapeString(am[1]))
			}
			res.Images = append(res.Images, DocumentImageItem{
				ID:       fmt.Sprintf("html-img-%d", i+1),
				FilePath: rel,
				URL:      src,
				Label:    alt,
			})
		}

		// data-video="webpubvid://?pub=...&issue=...&track=...&docid=..."
		for _, m := range htmlDataVidRe.FindAllStringSubmatch(doc.HTML, -1) {
			raw := html.UnescapeString(m[1])
			u, uerr := url.Parse(raw)
			if uerr != nil {
				continue
			}
			q := u.Query()
			pub := strings.TrimSpace(q.Get("pub"))
			issue, _ := strconv.Atoi(strings.TrimSpace(q.Get("issue")))
			track, _ := strconv.Atoi(strings.TrimSpace(q.Get("track")))
			did, _ := strconv.Atoi(strings.TrimSpace(q.Get("docid")))
			lank := strings.TrimSpace(q.Get("lank"))
			if pub != "" || did > 0 || lank != "" {
				ksLower := strings.ToLower(pub)
				isSong := ksLower == "sjjm" || ksLower == "sjj"
				songNum := 0
				if isSong {
					songNum = track
				}
				addRef(DocumentMediaRef{
					KeySymbol:      pub,
					IssueTagNumber: issue,
					Track:          track,
					MepsDocumentID: did,
					Lank:           lank,
					MimeType:       "video/mp4",
					IsSong:         isSong,
					SongNumber:     songNum,
					SourceHref:     raw,
				})
			}
		}

		// jw.org/finder?lank=...
		for _, m := range htmlFinderRe.FindAllStringSubmatch(doc.HTML, -1) {
			qStr := html.UnescapeString(m[1])
			q, qerr := url.ParseQuery(qStr)
			if qerr != nil {
				continue
			}
			lank := strings.TrimSpace(q.Get("lank"))
			if lank != "" && (strings.Contains(strings.ToUpper(lank), "VIDEO") || strings.Contains(strings.ToUpper(lank), "AUDIO") || strings.HasPrefix(strings.ToLower(lank), "pub-")) {
				// Avoid adding a duplicate if we already parsed this lank's pub+track via DocumentMultimedia/data-video
				alreadyMatched := false
				if strings.HasPrefix(strings.ToLower(lank), "pub-") {
					parts := strings.Split(strings.TrimPrefix(lank, "pub-"), "_")
					if len(parts) >= 2 {
						pSym := strings.ToLower(parts[0])
						for _, ex := range res.MediaRefs {
							if strings.ToLower(ex.KeySymbol) == pSym {
								alreadyMatched = true
								break
							}
						}
					}
				}
				if !alreadyMatched {
					addRef(DocumentMediaRef{
						Lank:       lank,
						MimeType:   "video/mp4",
						SourceHref: "https://www.jw.org/finder?" + qStr,
					})
				}
			}
		}

		// Song links: jwpub://p/<lang>:11020168XX/ (songs 1..161+)
		for _, m := range htmlSongHrefRe.FindAllStringSubmatch(doc.HTML, -1) {
			idNum, _ := strconv.Atoi(m[1])
			songNum := idNum - 1102016800
			if songNum >= 1 && songNum <= 200 {
				addRef(DocumentMediaRef{
					KeySymbol:  "sjjm",
					Track:      songNum,
					MimeType:   "video/mp4",
					IsSong:     true,
					SongNumber: songNum,
					SourceHref: m[0],
				})
			}
		}
	}

	return res, nil
}

// ExtractYeartextFromES parses the current year's Yeartext quote and Bible citation
// from the title/intro document of `es{YY}` ("Examining the Scriptures Daily").
func ExtractYeartextFromES(dbPath string) (string, string, error) {
	toc, err := GetTOC(dbPath)
	if err != nil {
		return "", "", err
	}
	candidates := []int{1, 0, 2}
	if toc.DefaultDocID != nil {
		candidates = append([]int{*toc.DefaultDocID}, candidates...)
	}
	for _, it := range toc.Items {
		if it.DocumentID != nil {
			candidates = append(candidates, *it.DocumentID)
		}
		if len(candidates) >= 8 {
			break
		}
	}

	seen := map[int]bool{}
	for _, docID := range candidates {
		if seen[docID] {
			continue
		}
		seen[docID] = true
		doc, derr := GetDocument(dbPath, docID, "")
		if derr != nil || doc.HTML == "" {
			continue
		}
		pm := yeartextPRe.FindStringSubmatch(doc.HTML)
		if len(pm) < 2 {
			continue
		}
		inner := pm[1]
		citation := ""
		if cm := yeartextCiteRe.FindStringSubmatch(inner); len(cm) >= 2 {
			citation = cleanYeartextSpaces(html.UnescapeString(htmlStripTagRe.ReplaceAllString(cm[1], "")))
			inner = strings.Replace(inner, cm[0], "", 1)
		}
		plain := cleanYeartextSpaces(html.UnescapeString(htmlStripTagRe.ReplaceAllString(inner, "")))
		// Strip leading label like "Yeartext ", "Годовой текст ", "Texto del año ", etc.
		if idx := strings.IndexAny(plain, "“«\"„"); idx >= 0 {
			plain = strings.TrimSpace(plain[idx:])
		}
		// Strip trailing em-dash / parentheses left behind after removing citation link
		plain = strings.TrimRight(plain, " \t\r\n—–-().")
		// Keep closing quote if present
		if strings.HasPrefix(plain, "“") && !strings.HasSuffix(plain, "”") {
			plain += "”"
		} else if strings.HasPrefix(plain, "«") && !strings.HasSuffix(plain, "»") {
			plain += "»"
		}
		if plain != "" {
			return plain, citation, nil
		}
	}
	return "", "", errors.New("yeartext not found in es publication")
}

func cleanYeartextSpaces(s string) string {
	s = strings.ReplaceAll(s, "\u200b", "")
	s = strings.ReplaceAll(s, "\u00a0", " ")
	return strings.TrimSpace(strings.Join(strings.Fields(s), " "))
}
