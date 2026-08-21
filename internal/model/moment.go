package model

import (
	"encoding/xml"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Moment 是一条朋友圈时间线记录。
type Moment struct {
	ID          string          `json:"id"`
	Time        time.Time       `json:"time"`
	UserName    string          `json:"userName"`
	NickName    string          `json:"nickName"`
	Content     string          `json:"content"`
	Type        int             `json:"type"`
	Title       string          `json:"title,omitempty"`
	Description string          `json:"description,omitempty"`
	Link        string          `json:"link,omitempty"`
	Media       []MomentMedia   `json:"media,omitempty"`
	Location    *MomentLocation `json:"location,omitempty"`
	Likes       []MomentLike    `json:"likes,omitempty"`
	Comments    []MomentComment `json:"comments,omitempty"`
}

type MomentMedia struct {
	ID          string `json:"id,omitempty"`
	Type        int    `json:"type"`
	URL         string `json:"url,omitempty"`
	ThumbURL    string `json:"thumbUrl,omitempty"`
	Description string `json:"description,omitempty"`
	Width       string `json:"width,omitempty"`
	Height      string `json:"height,omitempty"`
	Duration    string `json:"duration,omitempty"`
}

type MomentLocation struct {
	Name      string `json:"name,omitempty"`
	Address   string `json:"address,omitempty"`
	City      string `json:"city,omitempty"`
	Latitude  string `json:"latitude,omitempty"`
	Longitude string `json:"longitude,omitempty"`
}

type MomentLike struct {
	UserName string    `json:"userName"`
	NickName string    `json:"nickName"`
	Time     time.Time `json:"time,omitempty"`
}

type MomentComment struct {
	ID          string    `json:"id"`
	UserName    string    `json:"userName"`
	NickName    string    `json:"nickName"`
	Content     string    `json:"content"`
	Time        time.Time `json:"time,omitempty"`
	ReplyToID   string    `json:"replyToId,omitempty"`
	ReplyToName string    `json:"replyToName,omitempty"`
}

type snsDataItemXML struct {
	Timeline timelineObjectXML `xml:"TimelineObject"`
	Extra    localExtraInfoXML `xml:"LocalExtraInfo"`
}

type timelineObjectXML struct {
	ID          string           `xml:"id"`
	UserName    string           `xml:"username"`
	CreateTime  int64            `xml:"createTime"`
	ContentDesc string           `xml:"contentDesc"`
	Location    locationXML      `xml:"location"`
	Content     contentObjectXML `xml:"ContentObject"`
}

type contentObjectXML struct {
	Type        int           `xml:"type"`
	Title       string        `xml:"title"`
	Description string        `xml:"description"`
	ContentURL  string        `xml:"contentUrl"`
	Media       []snsMediaXML `xml:"mediaList>media"`
	Finder      finderFeedXML `xml:"finderFeed"`
}

type finderFeedXML struct {
	Description string           `xml:"desc"`
	Media       []finderMediaXML `xml:"mediaList>media"`
}

type snsURLXML struct {
	Value string `xml:",chardata"`
}

type snsSizeXML struct {
	Width  string `xml:"width,attr"`
	Height string `xml:"height,attr"`
}

type snsMediaXML struct {
	ID            string     `xml:"id"`
	Type          int        `xml:"type"`
	URL           snsURLXML  `xml:"url"`
	Thumb         snsURLXML  `xml:"thumb"`
	Description   string     `xml:"description"`
	Size          snsSizeXML `xml:"size"`
	VideoDuration string     `xml:"videoDuration"`
}

type finderMediaXML struct {
	Type          int    `xml:"mediaType"`
	URL           string `xml:"url"`
	ThumbURL      string `xml:"thumbUrl"`
	CoverURL      string `xml:"coverUrl"`
	Width         string `xml:"width"`
	Height        string `xml:"height"`
	VideoDuration string `xml:"videoPlayDuration"`
}

type locationXML struct {
	Name      string `xml:"poiName,attr"`
	Address   string `xml:"poiAddress,attr"`
	City      string `xml:"city,attr"`
	Latitude  string `xml:"latitude,attr"`
	Longitude string `xml:"longitude,attr"`
}

type localExtraInfoXML struct {
	NickName string                  `xml:"nickname"`
	Likes    []snsInteractionUserXML `xml:"like_user_list>user_comment"`
	Comments []snsInteractionUserXML `xml:"comment_user_list>user_comment"`
}

type snsInteractionUserXML struct {
	ID          string `xml:"comment_64id"`
	UserName    string `xml:"username"`
	NickName    string `xml:"nickname"`
	Content     string `xml:"content"`
	CreateTime  int64  `xml:"create_time"`
	ReplyToID   string `xml:"ref_comment_64id"`
	ReplyToName string `xml:"ref_nickname"`
	Deleted     int    `xml:"b_deleted"`
}

// ParseMomentXML 将 SnsTimeLine.content 转为稳定的 API 模型。
func ParseMomentXML(tid int64, fallbackUserName, raw string) (*Moment, error) {
	var data snsDataItemXML
	if err := xml.Unmarshal([]byte(raw), &data); err != nil {
		return nil, err
	}

	moment := &Moment{
		ID:          strings.TrimSpace(data.Timeline.ID),
		UserName:    strings.TrimSpace(data.Timeline.UserName),
		NickName:    strings.TrimSpace(data.Extra.NickName),
		Content:     strings.TrimSpace(data.Timeline.ContentDesc),
		Type:        data.Timeline.Content.Type,
		Title:       strings.TrimSpace(data.Timeline.Content.Title),
		Description: strings.TrimSpace(data.Timeline.Content.Description),
		Link:        strings.TrimSpace(data.Timeline.Content.ContentURL),
		Media:       make([]MomentMedia, 0),
		Likes:       make([]MomentLike, 0),
		Comments:    make([]MomentComment, 0),
	}
	if moment.ID == "" {
		moment.ID = strconv.FormatInt(tid, 10)
	}
	if moment.UserName == "" {
		moment.UserName = fallbackUserName
	}
	if data.Timeline.CreateTime > 0 {
		moment.Time = time.Unix(data.Timeline.CreateTime, 0)
	}
	if moment.Description == "" {
		moment.Description = strings.TrimSpace(data.Timeline.Content.Finder.Description)
	}

	for _, media := range data.Timeline.Content.Media {
		moment.Media = append(moment.Media, MomentMedia{
			ID:          strings.TrimSpace(media.ID),
			Type:        media.Type,
			URL:         strings.TrimSpace(media.URL.Value),
			ThumbURL:    strings.TrimSpace(media.Thumb.Value),
			Description: strings.TrimSpace(media.Description),
			Width:       strings.TrimSpace(media.Size.Width),
			Height:      strings.TrimSpace(media.Size.Height),
			Duration:    strings.TrimSpace(media.VideoDuration),
		})
	}
	for _, media := range data.Timeline.Content.Finder.Media {
		thumbURL := strings.TrimSpace(media.ThumbURL)
		if thumbURL == "" {
			thumbURL = strings.TrimSpace(media.CoverURL)
		}
		moment.Media = append(moment.Media, MomentMedia{
			Type:     media.Type,
			URL:      strings.TrimSpace(media.URL),
			ThumbURL: thumbURL,
			Width:    strings.TrimSpace(media.Width),
			Height:   strings.TrimSpace(media.Height),
			Duration: strings.TrimSpace(media.VideoDuration),
		})
	}

	location := data.Timeline.Location
	if location.Name != "" || location.Address != "" || location.City != "" ||
		location.Latitude != "" || location.Longitude != "" {
		moment.Location = &MomentLocation{
			Name:      strings.TrimSpace(location.Name),
			Address:   strings.TrimSpace(location.Address),
			City:      strings.TrimSpace(location.City),
			Latitude:  strings.TrimSpace(location.Latitude),
			Longitude: strings.TrimSpace(location.Longitude),
		}
	}

	for _, like := range data.Extra.Likes {
		if like.Deleted != 0 {
			continue
		}
		moment.Likes = append(moment.Likes, MomentLike{
			UserName: strings.TrimSpace(like.UserName),
			NickName: strings.TrimSpace(like.NickName),
			Time:     unixTime(like.CreateTime),
		})
	}
	for _, comment := range data.Extra.Comments {
		if comment.Deleted != 0 {
			continue
		}
		moment.Comments = append(moment.Comments, MomentComment{
			ID:          strings.TrimSpace(comment.ID),
			UserName:    strings.TrimSpace(comment.UserName),
			NickName:    strings.TrimSpace(comment.NickName),
			Content:     strings.TrimSpace(comment.Content),
			Time:        unixTime(comment.CreateTime),
			ReplyToID:   strings.TrimSpace(comment.ReplyToID),
			ReplyToName: strings.TrimSpace(comment.ReplyToName),
		})
	}
	return moment, nil
}

func unixTime(value int64) time.Time {
	if value <= 0 {
		return time.Time{}
	}
	return time.Unix(value, 0)
}

func (m *Moment) PlainText() string {
	displayName := m.NickName
	if displayName == "" {
		displayName = m.UserName
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf("%s %s(%s)\n", m.Time.Local().Format("2006-01-02 15:04:05"), displayName, m.UserName))
	if m.Content != "" {
		b.WriteString(m.Content)
		b.WriteString("\n")
	}
	if m.Title != "" || m.Link != "" {
		b.WriteString(fmt.Sprintf("[分享|%s](%s)\n", m.Title, m.Link))
	}
	if len(m.Media) > 0 {
		b.WriteString(fmt.Sprintf("媒体：%d 个\n", len(m.Media)))
	}
	b.WriteString(fmt.Sprintf("点赞：%d，评论：%d", len(m.Likes), len(m.Comments)))
	return strings.TrimSpace(b.String())
}

func (m *Moment) CSV() []string {
	return []string{
		m.Time.Local().Format("2006-01-02 15:04:05"),
		m.UserName,
		m.NickName,
		m.Content,
		m.Title,
		m.Link,
		strconv.Itoa(len(m.Media)),
		strconv.Itoa(len(m.Likes)),
		strconv.Itoa(len(m.Comments)),
	}
}
