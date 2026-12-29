package store

import "strings"

// Category constants used for deterministic extension classification.
const (
	CategoryImages       = "Images"
	CategoryVideos       = "Videos"
	CategoryAudio        = "Audio"
	CategoryDocuments    = "Documents"
	CategoryArchives     = "Archives"
	CategoryCode         = "Code and development"
	CategoryApplications = "Applications and executables"
	CategorySystem       = "System and miscellaneous"
	CategoryOther        = "Other"
)

// AllCategories lists all supported storage categories in display order.
var AllCategories = []string{
	CategoryImages,
	CategoryVideos,
	CategoryAudio,
	CategoryDocuments,
	CategoryArchives,
	CategoryCode,
	CategoryApplications,
	CategorySystem,
	CategoryOther,
}

var extensionCategories = map[string]string{
	// Images
	".jpg":  CategoryImages,
	".jpeg": CategoryImages,
	".png":  CategoryImages,
	".gif":  CategoryImages,
	".webp": CategoryImages,
	".bmp":  CategoryImages,
	".tiff": CategoryImages,
	".tif":  CategoryImages,
	".svg":  CategoryImages,
	".ico":  CategoryImages,
	".heic": CategoryImages,
	".heif": CategoryImages,
	".avif": CategoryImages,
	".raw":  CategoryImages,
	".cr2":  CategoryImages,
	".nef":  CategoryImages,
	".dng":  CategoryImages,
	".psd":  CategoryImages,

	// Videos
	".mp4":  CategoryVideos,
	".mkv":  CategoryVideos,
	".mov":  CategoryVideos,
	".avi":  CategoryVideos,
	".wmv":  CategoryVideos,
	".flv":  CategoryVideos,
	".webm": CategoryVideos,
	".m4v":  CategoryVideos,
	".mpg":  CategoryVideos,
	".mpeg": CategoryVideos,
	".3gp":  CategoryVideos,
	".ts":   CategoryVideos, // Note: mapped below if ambiguous; videos use .m2ts/.mts/.vob
	".m2ts": CategoryVideos,
	".mts":  CategoryVideos,
	".vob":  CategoryVideos,

	// Audio
	".mp3":  CategoryAudio,
	".wav":  CategoryAudio,
	".flac": CategoryAudio,
	".aac":  CategoryAudio,
	".ogg":  CategoryAudio,
	".opus": CategoryAudio,
	".m4a":  CategoryAudio,
	".wma":  CategoryAudio,
	".aiff": CategoryAudio,
	".mid":  CategoryAudio,
	".midi": CategoryAudio,

	// Documents
	".pdf":     CategoryDocuments,
	".doc":     CategoryDocuments,
	".docx":    CategoryDocuments,
	".xls":     CategoryDocuments,
	".xlsx":    CategoryDocuments,
	".ppt":     CategoryDocuments,
	".pptx":    CategoryDocuments,
	".odt":     CategoryDocuments,
	".ods":     CategoryDocuments,
	".odp":     CategoryDocuments,
	".txt":     CategoryDocuments,
	".rtf":     CategoryDocuments,
	".md":      CategoryDocuments,
	".csv":     CategoryDocuments,
	".tsv":     CategoryDocuments,
	".epub":    CategoryDocuments,
	".mobi":    CategoryDocuments,
	".tex":     CategoryDocuments,
	".pages":   CategoryDocuments,
	".numbers": CategoryDocuments,
	".key":     CategoryDocuments,

	// Archives
	".zip": CategoryArchives,
	".rar": CategoryArchives,
	".7z":  CategoryArchives,
	".tar": CategoryArchives,
	".gz":  CategoryArchives,
	".tgz": CategoryArchives,
	".bz2": CategoryArchives,
	".xz":  CategoryArchives,
	".zst": CategoryArchives,
	".iso": CategoryArchives,
	".cab": CategoryArchives,
	".lz4": CategoryArchives,
	".whl": CategoryArchives,

	// Code and development
	".go":      CategoryCode,
	".js":      CategoryCode,
	".mjs":     CategoryCode,
	".cjs":     CategoryCode,
	".jsx":     CategoryCode,
	".tsx":     CategoryCode,
	".py":      CategoryCode,
	".java":    CategoryCode,
	".kt":      CategoryCode,
	".kts":     CategoryCode,
	".c":       CategoryCode,
	".h":       CategoryCode,
	".cpp":     CategoryCode,
	".cc":      CategoryCode,
	".hpp":     CategoryCode,
	".cs":      CategoryCode,
	".rs":      CategoryCode,
	".rb":      CategoryCode,
	".php":     CategoryCode,
	".swift":   CategoryCode,
	".scala":   CategoryCode,
	".html":    CategoryCode,
	".css":     CategoryCode,
	".scss":    CategoryCode,
	".sass":    CategoryCode,
	".less":    CategoryCode,
	".json":    CategoryCode,
	".yaml":    CategoryCode,
	".yml":     CategoryCode,
	".toml":    CategoryCode,
	".xml":     CategoryCode,
	".sql":     CategoryCode,
	".sh":      CategoryCode,
	".bash":    CategoryCode,
	".zsh":     CategoryCode,
	".ps1":     CategoryCode,
	".bat":     CategoryCode,
	".cmd":     CategoryCode,
	".wasm":    CategoryCode,
	".proto":   CategoryCode,
	".graphql": CategoryCode,
	".mod":     CategoryCode,
	".sum":     CategoryCode,
	".lock":    CategoryCode,
	".gradle":  CategoryCode,
	".vue":     CategoryCode,
	".svelte":  CategoryCode,

	// Applications and executables
	".exe":      CategoryApplications,
	".msi":      CategoryApplications,
	".msix":     CategoryApplications,
	".appx":     CategoryApplications,
	".dmg":      CategoryApplications,
	".pkg":      CategoryApplications,
	".app":      CategoryApplications,
	".deb":      CategoryApplications,
	".rpm":      CategoryApplications,
	".appimage": CategoryApplications,
	".apk":      CategoryApplications,
	".jar":      CategoryApplications,
	".bin":      CategoryApplications,
	".com":      CategoryApplications,

	// System and miscellaneous
	".dll":      CategorySystem,
	".sys":      CategorySystem,
	".drv":      CategorySystem,
	".so":       CategorySystem,
	".dylib":    CategorySystem,
	".lib":      CategorySystem,
	".a":        CategorySystem,
	".o":        CategorySystem,
	".obj":      CategorySystem,
	".pdb":      CategorySystem,
	".log":      CategorySystem,
	".tmp":      CategorySystem,
	".temp":     CategorySystem,
	".cache":    CategorySystem,
	".bak":      CategorySystem,
	".old":      CategorySystem,
	".dmp":      CategorySystem,
	".dat":      CategorySystem,
	".ini":      CategorySystem,
	".cfg":      CategorySystem,
	".conf":     CategorySystem,
	".reg":      CategorySystem,
	".lnk":      CategorySystem,
	".db":       CategorySystem,
	".sqlite":   CategorySystem,
	".sqlite3":  CategorySystem,
	".wal":      CategorySystem,
	".shm":      CategorySystem,
	".vhdx":     CategorySystem,
	".vhd":      CategorySystem,
	".vmdk":     CategorySystem,
	".pf":       CategorySystem,
	".evtx":     CategorySystem,
	".etl":      CategorySystem,
	".cat":      CategorySystem,
	".inf":      CategorySystem,
	".manifest": CategorySystem,
	".ttf":      CategorySystem,
	".otf":      CategorySystem,
	".woff":     CategorySystem,
	".woff2":    CategorySystem,
}

func init() {
	// Treat .ts as TypeScript (Code and development) in this desktop analyzer.
	extensionCategories[".ts"] = CategoryCode
}

// CategorizeExtension returns the deterministic category for a file extension.
// Extensions are normalized to lowercase with a leading dot; unknown or empty
// extensions map to CategoryOther.
func CategorizeExtension(ext string) string {
	norm := normalizeExtension(ext)
	if norm == "" {
		return CategoryOther
	}
	if cat, ok := extensionCategories[norm]; ok {
		return cat
	}
	return CategoryOther
}

func normalizeExtension(ext string) string {
	s := strings.ToLower(strings.TrimSpace(ext))
	if s == "" {
		return ""
	}
	if !strings.HasPrefix(s, ".") {
		s = "." + s
	}
	return s
}

// ExtensionsForCategory returns all known extensions mapped to the given category.
// Returns nil if category is CategoryOther or unrecognized.
func ExtensionsForCategory(category string) []string {
	if category == "" || category == CategoryOther {
		return nil
	}
	var out []string
	for ext, cat := range extensionCategories {
		if cat == category {
			out = append(out, ext)
		}
	}
	return out
}

// AllKnownExtensions returns every extension present in the deterministic mapping.
func AllKnownExtensions() []string {
	out := make([]string, 0, len(extensionCategories))
	for ext := range extensionCategories {
		out = append(out, ext)
	}
	return out
}
