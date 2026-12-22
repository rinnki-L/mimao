// Package models holds the domain models of the music module (Go counterpart
// of lib/music/models/). Endpoint packages produce these values; UI consumes
// only these types.
package models

// ArtistRef is a Kugou artist reference.
type ArtistRef struct {
	ID   *int   `json:"id"`
	Name string `json:"name"`
}

// AudioResource is one quality entry folded from flat or nested wire fields.
type AudioResource struct {
	Quality     string  `json:"quality"`
	Hash        *string `json:"hash"`
	SizeBytes   *int    `json:"sizeBytes"`
	DurationMs  *int    `json:"durationMs"`
	BitRateBps  *int    `json:"bitRateBps"`
	Extension   *string `json:"extension"`
	Privilege   *int    `json:"privilege"`
	PayType     *int    `json:"payType"`
	FailureCode *int    `json:"failureCode"`
}

// Song is a track summary (domain.rs SongSummary).
type Song struct {
	ID         string          `json:"id"`
	AudioID    *int            `json:"audioId"`
	Hash       string          `json:"hash"`
	Title      string          `json:"title"`
	Artists    []ArtistRef     `json:"artists"`
	AlbumID    string          `json:"albumId"`
	AlbumTitle string          `json:"albumTitle"`
	DurationMs *int            `json:"durationMs"`
	CoverURL   string          `json:"coverUrl"`
	Privilege  *int            `json:"privilege"`
	Resources  []AudioResource `json:"resources"`
}

// ArtistText renders the display artist string ("A / B / C").
func (s Song) ArtistText() string {
	names := make([]string, 0, len(s.Artists))
	for _, a := range s.Artists {
		names = append(names, a.Name)
	}
	return joinStrings(names, " / ")
}

func joinStrings(parts []string, sep string) string {
	out := ""
	for i, p := range parts {
		if i > 0 {
			out += sep
		}
		out += p
	}
	return out
}

// MusicRef is the module's authoritative key. Music has no source dimension.
type MusicRef struct{ ID string }

const KugouSourceName = "kugou"

// MusicRefOf derives the authoritative key: MixSongID first, then hash.
func MusicRefOf(s Song) (MusicRef, error) {
	if s.ID != "" {
		return MusicRef{ID: s.ID}, nil
	}
	if s.Hash != "" {
		return MusicRef{ID: s.Hash}, nil
	}
	return MusicRef{}, errMissingSongID()
}

func errMissingSongID() error {
	return &missingSongIDError{}
}

type missingSongIDError struct{}

func (*missingSongIDError) Error() string { return "曲目缺少 id 与 hash，无法构造 MusicRef" }

// Page is a generic paginated result.
type Page[T any] struct {
	Page     *int `json:"page,omitempty"`
	PageSize *int `json:"pageSize,omitempty"`
	Total    *int `json:"total,omitempty"`
	Items    []T  `json:"items"`
}

// Quality is the 8-step quality enum from song_url_auth_merge.rs.
type Quality string

const (
	QualityStandard   Quality = "standard"
	QualityHigher     Quality = "higher"
	QualityFlac       Quality = "flac"
	QualityHiRes      Quality = "hiRes"
	QualityViperTape  Quality = "viperTape"
	QualityViperClear Quality = "viperClear"
	QualityViperAtmos Quality = "viperAtmos"
	QualityAutomatic  Quality = "automatic"
)

// TrackerQuality maps a quality to the tracker wire value.
func TrackerQuality(q Quality) string {
	switch q {
	case QualityStandard, QualityAutomatic:
		return "128"
	case QualityHigher:
		return "320"
	case QualityFlac:
		return "flac"
	case QualityHiRes:
		return "high"
	case QualityViperTape:
		return "viper_tape"
	case QualityViperClear:
		return "viper_clear"
	case QualityViperAtmos:
		return "viper_atmos"
	default:
		return "128"
	}
}

// PlaybackSource is the resolved playable URL set.
type PlaybackSource struct {
	Hash              string   `json:"hash"`
	URLs              []string `json:"urls"`
	BackupURLs        []string `json:"backupUrls"`
	FileSizeBytes     *int     `json:"fileSizeBytes"`
	BitRateBps        *int     `json:"bitRateBps"`
	DurationMs        *int     `json:"durationMs"`
	StandardDurationMs *int    `json:"standardDurationMs"`
	Extension         string   `json:"extension"`
	FileName          string   `json:"fileName"`
	FileHead          *int     `json:"fileHead"`
	Loudness          *float64 `json:"loudness"`
	Peak              *float64 `json:"peak"`
	Gain              *float64 `json:"gain"`
}

// PrimaryURL returns the first playable URL, or "" when none.
func (p PlaybackSource) PrimaryURL() string {
	if len(p.URLs) == 0 {
		return ""
	}
	return p.URLs[0]
}

// Catalog summaries (domain.rs AlbumSummary / ArtistSummary / PlaylistSummary).
type AlbumSummary struct {
	ID          *int        `json:"id"`
	Title       string      `json:"title"`
	Artists     []ArtistRef `json:"artists"`
	CoverURL    string      `json:"coverUrl"`
	SongCount   *int        `json:"songCount"`
	PublishedAt string      `json:"publishedAt"`
}

type ArtistSummary struct {
	ID         *int   `json:"id"`
	Name       string `json:"name"`
	AvatarURL  string `json:"avatarUrl"`
	AlbumCount *int   `json:"albumCount"`
	SongCount  *int   `json:"songCount"`
	Fans       *int   `json:"fans"`
}

type PlaylistSummary struct {
	ID          *int   `json:"id"`
	GlobalID    string `json:"globalId"`
	Title       string `json:"title"`
	CreatorID   string `json:"creatorId"`
	CreatorName string `json:"creatorName"`
	CoverURL    string `json:"coverUrl"`
	SongCount   *int   `json:"songCount"`
	PlayCount   *int   `json:"playCount"`
}

type PlaylistTag struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type LyricHit struct {
	Song    Song `json:"song"`
	LyricID *int `json:"lyricId"`
	Excerpt string `json:"excerpt"`
}

// AlbumDetail is the album detail response.
type AlbumDetail struct {
	ID          *int        `json:"id"`
	Title       string      `json:"title"`
	Artists     []ArtistRef `json:"artists"`
	CoverURL    string      `json:"coverUrl"`
	PublishedAt string      `json:"publishedAt"`
	Publisher   string      `json:"publisher"`
	Description string      `json:"description"`
	Language    string      `json:"language"`
	Category    string      `json:"category"`
	Heat        *int        `json:"heat"`
	Quality     *int        `json:"quality"`
	Exclusive   *bool       `json:"exclusive"`
	Published   *bool       `json:"published"`
}

// AlbumTrack is one track from album_songs.
type AlbumTrack struct {
	Song       Song   `json:"song"`
	DiscNumber *int   `json:"discNumber"`
	TrackOrder *int   `json:"trackOrder"`
}

type AlbumTracks struct {
	Page      Page[AlbumTrack] `json:"page"`
	DiscCount *int             `json:"discCount"`
}

// ArtistDetail is the artist detail response.
type ArtistDetail struct {
	ID          *int   `json:"id"`
	Name        string `json:"name"`
	AvatarURL   string `json:"avatarUrl"`
	Description string `json:"description"`
	Birthday    string `json:"birthday"`
	Fans        *int   `json:"fans"`
	AlbumCount  *int   `json:"albumCount"`
	MvCount     *int   `json:"mvCount"`
	Published   *bool  `json:"published"`
}

type ArtistSong struct {
	Song       Song            `json:"song"`
	Resources  []AudioResource `json:"resources"`
	DurationMs *int            `json:"durationMs"`
}

// Rank is a chart entry (rank_models.rs).
type Rank struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Subtitle    string `json:"subtitle"`
	CoverURL    string `json:"coverUrl"`
	Tags        string `json:"tags"`
	TopSongName string `json:"topSongName"`
	RankType    *int   `json:"rankType"`
}

type RankSong struct {
	Song       Song            `json:"song"`
	Position   *int            `json:"position"`
	Resources  []AudioResource `json:"resources"`
}

type RankSongs struct {
	Total *int        `json:"total"`
	Songs []RankSong  `json:"songs"`
}

type RankNewSongs struct {
	Total *int   `json:"total"`
	Songs []Song `json:"songs"`
}

type RankPlaylistCard struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	CoverURL  string `json:"coverUrl"`
	PlayCount *int   `json:"playCount"`
}

// Discovery models.
type DiscoveredItem struct {
	Song       *Song `json:"song,omitempty"`
	ItemType   string `json:"itemType"`
	Raw        any   `json:"raw,omitempty"`
}

type DiscoverRecommendations struct {
	Items        []DiscoveredItem `json:"items"`
	Unmapped     []any            `json:"unmappedItems"`
}

type DailyRecommendations struct {
	Songs    []Song `json:"songs"`
	Date     string `json:"date"`
	Subtitle string `json:"subtitle"`
}

type SongClimaxSegment struct {
	StartMs *int `json:"startMs"`
	EndMs   *int `json:"endMs"`
}

// Playlist read models.
type PlaylistDetail struct {
	GlobalID         string `json:"globalId"`
	PublicID         *int   `json:"publicId"`
	Title            string `json:"title"`
	Description      string `json:"description"`
	CoverURL         string `json:"coverUrl"`
	CreatorID        *int   `json:"creatorId"`
	CreatorListID    *int   `json:"creatorListId"`
	CreatorName      string `json:"creatorName"`
	CreatorAvatarURL string `json:"creatorAvatarUrl"`
	SongCount        *int   `json:"songCount"`
	Revision         *int   `json:"revision"`
	PublishedAt      string `json:"publishedAt"`
	CollectionCount  *int   `json:"collectionCount"`
	Private          *bool  `json:"private"`
	Published        *bool  `json:"published"`
	Tags             *string `json:"tags"`
	CreatedAtSeconds *int   `json:"createdAtSeconds"`
	UpdatedAtSeconds *int   `json:"updatedAtSeconds"`
}

type PlaylistTrack struct {
	Song       Song   `json:"song"`
	DurationMs *int   `json:"durationMs"`
	FileHash   string `json:"fileHash"`
}

type UserPlaylist struct {
	CloudListID     *int   `json:"cloudListId"`
	GlobalID        string `json:"globalId"`
	Title           string `json:"title"`
	Description     *string `json:"description"`
	Tags            *string `json:"tags"`
	CoverURL        string `json:"coverUrl"`
	SongCount       *int   `json:"songCount"`
	PlayCount       *int   `json:"playCount"`
	Kind            *int   `json:"kind"`
	IsPrivate       *bool  `json:"isPrivate"`
	TotalRevision   *int   `json:"totalRevision"`
	SortIndex       *int   `json:"sortIndex"`
}

type UserPlaylists struct {
	Page            Page[UserPlaylist] `json:"page"`
	UserID          *int               `json:"userId"`
	TotalRevision   *int               `json:"totalRevision"`
	CollectionCount *int               `json:"collectionCount"`
	AlbumCount      *int               `json:"albumCount"`
}

// Playlist write models.
type PlaylistKind int

const (
	PlaylistKindOwned      PlaylistKind = 0
	PlaylistKindCollection PlaylistKind = 1
)

func (k PlaylistKind) Wire() int { return int(k) }

type PlaylistAddCollection struct {
	Source          int
	CreatorID       *int
	CreatorListID   int
	CreatorGlobalID string
}

type PlaylistAddQuery struct {
	Title      string
	IsPrivate  bool
	Collection *PlaylistAddCollection
}

type PlaylistUpdateQuery struct {
	CloudListID     int
	Kind            PlaylistKind
	TotalRevision   int
	SortIndex       int
	Title           *string
	Description     string
	Tags            string
	CoverReference  *string
}

type PlaylistDelQuery struct {
	CloudListID int
}

type PlaylistTrackInput struct {
	Title    string
	Hash     string
	AlbumID  int
	SongID   int
}

type PlaylistTracksAddQuery struct {
	CloudListID int
	Tracks      []PlaylistTrackInput
}

type PlaylistTracksDelQuery struct {
	CloudListID int
	FileIDs     []int
}

type PlaylistChange struct {
	UserID                *int   `json:"userId"`
	CloudListID           *int   `json:"cloudListId"`
	PreviousTotalRevision *int   `json:"previousTotalRevision"`
	TotalRevision         *int   `json:"totalRevision"`
	PlaylistCount         *int   `json:"playlistCount"`
	ProviderStatus        *int   `json:"providerStatus"`
	ResourceCode          *int   `json:"resourceCode"`
	CoverURL              string `json:"coverUrl"`
}

type CloudTrackChange struct {
	UserID           *int `json:"userId"`
	CloudListID      *int `json:"cloudListId"`
	ProviderStatus   *int `json:"providerStatus"`
	PreviousRevision *int `json:"previousRevision"`
	Revision         *int `json:"revision"`
	SongCount        *int `json:"songCount"`
}

// User profile and verification models.
type UserProfile struct {
	ID                int    `json:"id"`
	Nickname          string `json:"nickname"`
	AvatarURL         string `json:"avatarUrl"`
	Gender            *int   `json:"gender"`
	VipType           *int   `json:"vipType"`
	Follows           *int   `json:"follows"`
	Fans              *int   `json:"fans"`
	Biography         string `json:"biography"`
	Friends           *int   `json:"friends"`
	Grade             *int   `json:"grade"`
	ListeningMinutes  *int   `json:"listeningMinutes"`
	Visitors          *int   `json:"visitors"`
	RegisteredAtSecs  *int   `json:"registeredAtSeconds"`
	Province          string `json:"province"`
	City              string `json:"city"`
	IPLocation        string `json:"ipLocation"`
	Birthday          string `json:"birthday"`
}

type QrLoginSession struct {
	Key         string `json:"key"`
	ImageDataURL string `json:"imageDataUrl"`
}

type QrLoginState string

const (
	QrStateExpired    QrLoginState = "expired"
	QrStateWaiting    QrLoginState = "waiting"
	QrStateScanned    QrLoginState = "scanned"
	QrStateAuthorized QrLoginState = "authorized"
)

type QrAuthorization struct {
	UserID   int    `json:"userId"`
	Token    string `json:"token"`
	Nickname string `json:"nickname"`
	AvatarURL string `json:"avatarUrl"`
}

type QrLoginStatus struct {
	State         QrLoginState     `json:"state"`
	Authorization *QrAuthorization `json:"authorization,omitempty"`
}

type VerificationConfiguration struct {
	SessionID      *string        `json:"sessionId"`
	AppID          *int           `json:"appId"`
	AvailableTypes []int          `json:"availableTypes"`
	PartnerStatus  map[string]int `json:"partnerStatus"`
}

type VerifyUserInfoQuery struct {
	EventID    string
	VerifyType int
	Proof      string
}

type VerifyAcknowledgement struct {
	Accepted bool   `json:"accepted"`
	Message  string `json:"message"`
}

// LyricDownload carries the base64 text only; decoding is the lyric parser's job.
type LyricDownload struct {
	Format   string `json:"format"`
	Encoding string `json:"encoding"`
	Content  string `json:"content"`
}

// ListenReport models.
type ListenReportEvent string

const (
	ListenReportStart ListenReportEvent = "start"
	ListenReportEnd   ListenReportEvent = "end"
)

type ListenReportQuery struct {
	MixSongID int
	Event     ListenReportEvent
	DurationMs *int
	Completed bool
}

type ListenReportAcceptance struct {
	Accepted bool `json:"accepted"`
}
