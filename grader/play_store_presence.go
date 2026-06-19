package grader

import (
	"appbuilder-grader/models"
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/text/encoding/unicode"
	"golang.org/x/text/transform"
)

// Global mutable variable - do we have access to GCS for install information checks?
var HasGCSAccess = true

func (g *Grader) checkPlayStorePresence() models.Category {
	cat := models.Category{
		Name:        "categories.play_store_presence_name",
		Description: "categories.play_store_presence_desc",
		Weight:      1.0,
		LineItems:   make([]models.LineItem, 0),
	}

	cat.LineItems = append(cat.LineItems, g.checkAppDescription())
	cat.LineItems = append(cat.LineItems, g.checkLocalizedDescriptionLWC())
	cat.LineItems = append(cat.LineItems, g.checkLocalizedDescriptionVernacular())
	cat.LineItems = append(cat.LineItems, g.checkPhoneScreenshots())
	cat.LineItems = append(cat.LineItems, g.checkTabletScreenshots())
	cat.LineItems = append(cat.LineItems, g.checkEnhancedScreenshots())
	cat.LineItems = append(cat.LineItems, g.checkDemoVideo())
	cat.LineItems = append(cat.LineItems, g.checkInstallInformation())

	return cat
}

func (g *Grader) checkAppDescription() models.LineItem {
	item := models.LineItem{
		Name:        "line_items.app_description_name",
		Description: "line_items.app_description_desc",
		MaxScore:    1.0,
		Status:      models.StatusSuggested,
		Details:     "details.app_description_missing",
	}

	for _, listing := range g.playListingLocales() {
		if listing.hasMeaningfulDescription() {
			item.Score = 1.0
			item.Status = models.StatusPass
			item.SetDetails("details.app_description_found", listing.locale)
			return item
		}
	}
	return item
}

func (g *Grader) checkLocalizedDescriptionLWC() models.LineItem {
	item := models.LineItem{
		Name:        "line_items.localized_description_lwc_name",
		Description: "line_items.localized_description_lwc_desc",
		MaxScore:    1.0,
		Status:      models.StatusSuggested,
		Details:     "details.localized_description_lwc_missing",
	}

	primaryBase := g.primaryLanguageBase()
	for _, listing := range g.playListingLocales() {
		base := languageBase(listing.locale)
		if base != "" && base != "en" && base != primaryBase && listing.hasMeaningfulDescription() {
			item.Score = 1.0
			item.Status = models.StatusPass
			item.SetDetails("details.localized_description_lwc_found", listing.locale)
			return item
		}
	}
	return item
}

func (g *Grader) checkLocalizedDescriptionVernacular() models.LineItem {
	item := models.LineItem{
		Name:        "line_items.localized_description_vernacular_name",
		Description: "line_items.localized_description_vernacular_desc",
		MaxScore:    1.0,
		Status:      models.StatusSuggested,
		Details:     "details.localized_description_vernacular_missing",
	}

	primaryBase := g.primaryLanguageBase()
	if primaryBase == "" {
		return item
	}
	for _, listing := range g.playListingLocales() {
		if languageBase(listing.locale) == primaryBase && listing.hasMeaningfulDescription() {
			item.Score = 1.0
			item.Status = models.StatusPass
			item.SetDetails("details.localized_description_vernacular_found", listing.locale)
			return item
		}
	}
	return item
}

func (g *Grader) checkPhoneScreenshots() models.LineItem {
	item := models.LineItem{
		Name:        "line_items.phone_screenshots_name",
		Description: "line_items.phone_screenshots_desc",
		MaxScore:    1.0,
		Status:      models.StatusSuggested,
		Details:     "details.phone_screenshots_missing",
	}

	if count := g.countPlayListingImages("phoneScreenshots"); count > 0 {
		item.Score = 1.0
		item.Status = models.StatusPass
		item.SetDetails("details.phone_screenshots_found", count)
	}
	return item
}

func (g *Grader) checkTabletScreenshots() models.LineItem {
	item := models.LineItem{
		Name:        "line_items.tablet_screenshots_name",
		Description: "line_items.tablet_screenshots_desc",
		MaxScore:    1.0,
		Status:      models.StatusSuggested,
		Details:     "details.tablet_screenshots_missing",
	}

	count := g.countPlayListingImages("sevenInchScreenshots") +
		g.countPlayListingImages("tenInchScreenshots")
	if count > 0 {
		item.Score = 1.0
		item.Status = models.StatusPass
		item.SetDetails("details.tablet_screenshots_found", count)
	}
	return item
}

func (g *Grader) checkEnhancedScreenshots() models.LineItem {
	return createIgnoredItem("line_items.enhanced_screenshots_name", "line_items.enhanced_screenshots_desc", 1.0)
}

func (g *Grader) checkDemoVideo() models.LineItem {
	item := models.LineItem{
		Name:        "line_items.demo_video_name",
		Description: "line_items.demo_video_desc",
		MaxScore:    1.0,
		Status:      models.StatusSuggested,
		Details:     "details.demo_video_missing",
	}

	for _, listing := range g.playListingLocales() {
		video := strings.TrimSpace(readTextFile(filepath.Join(listing.path, "video.txt")))
		if isVideoURL(video) {
			item.Score = 1.0
			item.Status = models.StatusPass
			item.SetDetails("details.demo_video_found", listing.locale)
			return item
		}
	}
	return item
}

// Check Active Device Installs from GCS files
func (g *Grader) checkInstallInformation() models.LineItem {
	item := models.LineItem{
		Name:        "line_items.install_information_name",
		Description: "line_items.install_information_desc",
		MaxScore:    1.0,
		Status:      models.StatusSuggested,
		Details:     "details.install_information_missing",
	}

	if !HasGCSAccess {
		item.Status = models.StatusIgnored
		item.SetDetails("details.install_information_no_gcs_access")
		return item
	}

	// analytics files should have been downloaded to /tmp/analytics/ by the lambda handler if GCS access is available
	analyticsDir := "/tmp/analytics/"
	files, err := os.ReadDir(analyticsDir)
	if err != nil {
		item.SetDetails("details.install_information_gcs_access_error", err.Error())
		return item
	}
	// Look for files matching installs_[package_name]_yyyyMM_overview.csv and extract install numbers
	for _, file := range files {
		if file.IsDir() || !strings.HasPrefix(file.Name(), "installs_") || !strings.HasSuffix(file.Name(), "_overview.csv") {
			continue
		}
		// csv
		path := filepath.Join(analyticsDir, file.Name())
		file, err := os.Open(path)
		if err != nil {
			fmt.Printf("Error opening CSV file %s: %v\n", path, err)
			continue
		}
		defer file.Close()
		utf8Reader := transform.NewReader(file, unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewDecoder())
		rawContent, err := io.ReadAll(utf8Reader)
		if err != nil {
			fmt.Printf("Error reading CSV file %s: %v\n", file.Name(), err)
			continue
		}
		records, err := csv.NewReader(strings.NewReader(strings.TrimSpace(string(rawContent)))).ReadAll()
		if err != nil {
			fmt.Printf("Error parsing CSV file %s: %v\n", file.Name(), err)
			continue
		}
		// Look for "Active Device Installs" column and extract the value
		header := records[0]
		dateIndex := -1
		activeInstallsIndex := -1
		for i, col := range header {
			if strings.EqualFold(col, "Date") {
				dateIndex = i
			}
			if strings.EqualFold(col, "Active Device Installs") {
				activeInstallsIndex = i
				break
			}
		}
		if activeInstallsIndex == -1 {
			fmt.Printf("Column 'Active Device Installs' not found in file %s\n", file.Name())
			continue
		}
		if len(records) < 2 || activeInstallsIndex >= len(records[1]) {
			fmt.Printf("No data rows found in file %s or 'Active Device Installs' column index out of range\n", file.Name())
			continue
		}
		// Get first and last record values for Active Device Installs
		firstValue := records[1]
		lastValue := records[len(records)-1]
		if firstValue[activeInstallsIndex] != lastValue[activeInstallsIndex] || firstValue[activeInstallsIndex] != "0" {
			item.Score = 1.0
			item.Status = models.StatusPass
			item.SetDetails("details.install_information_found", firstValue[activeInstallsIndex], lastValue[activeInstallsIndex], firstValue[dateIndex], lastValue[dateIndex])
			return item
		}
	}
	return item
}

type playListingLocale struct {
	locale string
	path   string
}

func (g *Grader) playListingRoot() string {
	dataDir := g.dataDir()
	if dataDir == "" {
		return ""
	}
	root := filepath.Join(dataDir, "publish", "play-listing")
	if isDir(root) {
		return root
	}
	return ""
}

func (g *Grader) playListingLocales() []playListingLocale {
	root := g.playListingRoot()
	if root == "" {
		return nil
	}

	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	locales := make([]playListingLocale, 0)
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		path := filepath.Join(root, entry.Name())
		if hasPlayListingText(path) || isDir(filepath.Join(path, "images")) {
			locales = append(locales, playListingLocale{locale: entry.Name(), path: path})
		}
	}
	return locales
}

func hasPlayListingText(path string) bool {
	for _, filename := range []string{"title.txt", "short_description.txt", "full_description.txt"} {
		if strings.TrimSpace(readTextFile(filepath.Join(path, filename))) != "" {
			return true
		}
	}
	return false
}

func (listing playListingLocale) hasMeaningfulDescription() bool {
	title := strings.TrimSpace(readTextFile(filepath.Join(listing.path, "title.txt")))
	shortDescription := strings.TrimSpace(readTextFile(filepath.Join(listing.path, "short_description.txt")))
	fullDescription := strings.TrimSpace(readTextFile(filepath.Join(listing.path, "full_description.txt")))
	return title != "" &&
		len([]rune(shortDescription)) >= 20 &&
		len(strings.Fields(fullDescription)) >= 25
}

func (g *Grader) countPlayListingImages(folder string) int {
	total := 0
	for _, listing := range g.playListingLocales() {
		total += countImageFiles(filepath.Join(listing.path, "images", folder))
	}
	return total
}

func countImageFiles(root string) int {
	if !isDir(root) {
		return 0
	}
	count := 0
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if isImageFilename(d.Name()) {
			count++
		}
		return nil
	})
	return count
}

func isImageFilename(filename string) bool {
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".png", ".jpg", ".jpeg", ".webp":
		return true
	default:
		return false
	}
}

func isVideoURL(value string) bool {
	lower := strings.ToLower(strings.TrimSpace(value))
	return strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "http://")
}
