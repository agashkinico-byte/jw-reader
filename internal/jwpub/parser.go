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
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	_ "modernc.org/sqlite"
)

var (
	jwpubXorKey, _ = hex.DecodeString("11cbb5587e32846d4c26790c633da289f66fe5842a3a585ce1bc3a294af5ada7")
	mediaSrcRe     = regexp.MustCompile(`(?i)jwpub-media://([^"'\s<>]+)`)
	safeFolderRe   = regexp.MustCompile(`[^A-Za-z0-9._-]+`)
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
	IssueProperties map[string]any         `json:"issueProperties"`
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
	Class          string            `json:"class"`
	Title          string            `json:"title"`
	Subtitle       string            `json:"subtitle"`
	ContextTitle   string            `json:"context_title"`
	HTML           string            `json:"html"`
	Footnotes      map[string]string `json:"footnotes"`
	PrevDocID      *int              `json:"prev_doc_id"`
	NextDocID      *int              `json:"next_doc_id"`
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
	Book          int               `json:"book"`
	Chapter       int               `json:"chapter"`
	BookTitle     string            `json:"book_title"`
	ChapterTitle  string            `json:"chapter_title"`
	TotalChapters int               `json:"total_chapters"`
	IntroDocID    *int              `json:"intro_doc_id"`
	HTML          string            `json:"html"`
	Footnotes     map[string]string `json:"footnotes"`
	PrevChapter   map[string]int    `json:"prev_chapter"`
	NextChapter   map[string]int    `json:"next_chapter"`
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

func findSQLiteDB(dir string) string {
	var found string
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if strings.EqualFold(filepath.Ext(d.Name()), ".db") && found == "" {
			found = path
			return filepath.SkipAll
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
	s := string(b)
	if strings.Contains(s, "<") && strings.Contains(s, ">") {
		return true
	}
	for _, r := range s {
		if r == unicode.ReplacementChar {
			return false
		}
	}
	return len(b) > 0 && isPrintableSample(s)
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
		PrevChapter:   prevCh,
		NextChapter:   nextCh,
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
