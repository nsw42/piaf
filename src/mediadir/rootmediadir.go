package mediadir

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type RootMediaDirectory struct {
	RootMediaDirectory     string
	UnplayedMediaDirectory string
	PlayedMediaDirectory   string
	// Optional: if present, original files are downloaded here and processed into Unplayed
	DownloadedMediaDirectory string
	Contents                 *MediaDirectory
}

func ReadMediaDir(root string) (*RootMediaDirectory, error) {
	media := &RootMediaDirectory{
		RootMediaDirectory:       root,
		UnplayedMediaDirectory:   filepath.Join(root, "Unplayed"),
		PlayedMediaDirectory:     filepath.Join(root, "Played"),
		DownloadedMediaDirectory: filepath.Join(root, "Downloaded"),
	}

	if !IsDir(media.RootMediaDirectory) {
		return nil, fmt.Errorf("root media directory '%s' does not exist", root)
	}
	if !IsDir(media.UnplayedMediaDirectory) {
		return nil, fmt.Errorf("unplayed directory '%s' does not exist", root)
	}
	if !IsDir(media.PlayedMediaDirectory) {
		return nil, fmt.Errorf("played directory '%s' does not exist", root)
	}

	media.Contents = readMediaDir(media.UnplayedMediaDirectory, nil, media.UnplayedMediaDirectory)
	go media.Contents.GetMediaLengths()

	return media, nil
}

func (root *RootMediaDirectory) MarkFilePlayed(file *MediaFile) error {
	if !IsFile(file.Path) {
		return errors.New("file not found")
	}
	dest := filepath.Join(root.PlayedMediaDirectory, file.RelativePath)
	if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
		return err
	}
	// If there's an original downloaded version of the file, that's what gets
	// kept in Played, and the processed version in Unplayed is discarded
	downloaded := filepath.Join(root.DownloadedMediaDirectory, file.RelativePath)
	if IsFile(downloaded) {
		if err := os.Rename(downloaded, dest); err != nil {
			return err
		}
		if err := os.Remove(file.Path); err != nil {
			return err
		}
	} else {
		if err := os.Rename(file.Path, dest); err != nil {
			return err
		}
	}

	// Remove the file from our records
	mediaDir := file.Parent
	delete(mediaDir.Files, filepath.Base(file.Path))
	mediaDir.updateSortedFiles()

	// Recalculate totals from the cached data, from the file's parent up to the root
	for dir := mediaDir; dir != nil; dir = dir.Parent {
		dir.recalculateTotalDuration()
	}
	return nil
}

func (root *RootMediaDirectory) MarkFileUnplayed(relativePath string) error {
	src := filepath.Join(root.PlayedMediaDirectory, relativePath)
	if !IsFile(src) {
		return fmt.Errorf("file '%s' not found", src)
	}

	// If this instance processes downloaded files, return the file to Downloaded
	// so that it gets reprocessed, rather than putting the original in Unplayed
	if IsDir(root.DownloadedMediaDirectory) {
		dest := filepath.Join(root.DownloadedMediaDirectory, relativePath)
		if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
			return err
		}
		return os.Rename(src, dest)
	}

	dest := filepath.Join(root.UnplayedMediaDirectory, relativePath)
	if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
		return err
	}
	if err := os.Rename(src, dest); err != nil {
		return err
	}

	// Adding the file to our records requires refreshing our view of
	// its parent directory
	pathElts := make([]string, 0)
	filePath := relativePath
	for filePath != "" {
		dir, leaf := filepath.Split(filePath)
		pathElts = append(pathElts, leaf)
		filePath = strings.TrimSuffix(dir, string(filepath.Separator))
	}

	mediaDir := root.Contents
	for _, dir := range slices.Backward(pathElts) {
		subdir, found := mediaDir.SubDirectories[dir]
		if !found {
			// our records are incomplete or we're at the final element of the path
			mediaDir.Refresh()
			break
		} else {
			mediaDir = subdir
		}
	}

	return nil
}
