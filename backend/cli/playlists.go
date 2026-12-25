package cli

import (
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"

	"muse-app/backend/api"
	"muse-app/backend/playlist"
	"muse-app/backend/video"
)

// playlistRef is the membership summary embedded in `show`.
type playlistRef struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	BuiltIn bool   `json:"builtIn,omitempty"`
}

type playlistListResponse struct {
	Items    []playlist.Playlist `json:"items"`
	Total    int                 `json:"total"`
	Returned int                 `json:"returned"`
	Limit    int                 `json:"limit"`
	Offset   int                 `json:"offset"`
}

func runPlaylists(global globalOptions, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("playlists", flag.ContinueOnError)
	var limit, offset int
	addPagingFlags(fs, &limit, &offset)
	help, err := parseFlags(fs, args, stdout, "muse-cli playlists [flags]")
	if err != nil || help {
		return err
	}
	if fs.NArg() != 0 {
		return usageError("playlists 不接受位置参数；用 `list --playlist <ID|名称>` 查看片单里的影片")
	}
	if err := validatePaging(limit, offset); err != nil {
		return err
	}

	handle, err := openLibrary(global, stderr)
	if err != nil {
		return err
	}
	defer handle.Close()
	items, err := handle.lib.ListPlaylists()
	if err != nil {
		return databaseError("读取片单失败：%v", err)
	}
	total := len(items)
	page := paginate(items, limit, offset)
	if global.JSON {
		return writeJSON(stdout, playlistListResponse{
			Items: page, Total: total, Returned: len(page), Limit: limit, Offset: offset,
		})
	}
	printPlaylistsTable(stdout, page)
	return nil
}

func printPlaylistsTable(w io.Writer, items []playlist.Playlist) {
	if len(items) == 0 {
		writeln(w, "没有片单")
		return
	}
	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	writeln(tw, "ID\tNAME\tCOUNT\tBUILTIN")
	for _, item := range items {
		writef(tw, "%d\t%s\t%d\t%s\n", item.ID, item.Name, item.Count, yesNo(item.BuiltIn))
	}
	_ = tw.Flush()
}

// resolvePlaylist accepts a numeric ID (0 is the built-in 稍后再看 queue) or a
// case-insensitive name. Playlist names are unique, so a name never needs
// ambiguity handling like video selectors do.
func resolvePlaylist(lib *api.Library, selector string) (playlist.Playlist, error) {
	selector = strings.TrimSpace(selector)
	if selector == "" {
		return playlist.Playlist{}, usageError("--playlist 需要一个片单 ID 或名称")
	}
	items, err := lib.ListPlaylists()
	if err != nil {
		return playlist.Playlist{}, databaseError("读取片单失败：%v", err)
	}
	if id, err := strconv.ParseInt(selector, 10, 64); err == nil {
		for _, item := range items {
			if item.ID == id {
				return item, nil
			}
		}
	}
	for _, item := range items {
		if strings.EqualFold(strings.TrimSpace(item.Name), selector) {
			return item, nil
		}
	}
	return playlist.Playlist{}, notFoundError("找不到片单 %q；运行 muse-cli playlists 查看可用片单", selector)
}

// playlistMembership returns the active favorite IDs in one playlist. The
// pinned 稍后再看 playlist is synthesized by the façade from videos.watch_later_at,
// so it goes through the same PlaylistVideos call as custom playlists.
func playlistMembership(lib *api.Library, selector string) (map[int64]bool, error) {
	selected, err := resolvePlaylist(lib, selector)
	if err != nil {
		return nil, err
	}
	videos, err := lib.PlaylistVideos(selected.ID)
	if err != nil {
		return nil, databaseError("读取片单 %q 的影片失败：%v", selected.Name, err)
	}
	members := make(map[int64]bool, len(videos))
	for _, v := range videos {
		members[v.ID] = true
	}
	return members, nil
}

func filterByIDSet(videos []video.Video, members map[int64]bool) []video.Video {
	out := make([]video.Video, 0, len(videos))
	for _, v := range videos {
		if members[v.ID] {
			out = append(out, v)
		}
	}
	return out
}

// videoPlaylists lists the playlists holding one favorite, 稍后再看 first when
// it is in the queue, matching api.Library.PlaylistsForVideo's order.
func videoPlaylists(lib *api.Library, videoID int64) ([]playlistRef, error) {
	ids, err := lib.PlaylistsForVideo(videoID)
	if err != nil {
		return nil, databaseError("读取影片片单失败：%v", err)
	}
	all, err := lib.ListPlaylists()
	if err != nil {
		return nil, databaseError("读取片单失败：%v", err)
	}
	byID := make(map[int64]playlist.Playlist, len(all))
	for _, item := range all {
		byID[item.ID] = item
	}
	refs := make([]playlistRef, 0, len(ids))
	for _, id := range ids {
		if item, ok := byID[id]; ok {
			refs = append(refs, playlistRef{ID: item.ID, Name: item.Name, BuiltIn: item.BuiltIn})
			continue
		}
		if id == playlist.WatchLaterID {
			refs = append(refs, playlistRef{ID: id, Name: playlist.WatchLaterName, BuiltIn: true})
			continue
		}
		refs = append(refs, playlistRef{ID: id})
	}
	return refs, nil
}

func formatPlaylistRefs(refs []playlistRef) string {
	if len(refs) == 0 {
		return "-"
	}
	parts := make([]string, 0, len(refs))
	for _, ref := range refs {
		parts = append(parts, fmt.Sprintf("#%d %s", ref.ID, ref.Name))
	}
	return strings.Join(parts, ", ")
}
