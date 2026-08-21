package model

import "testing"

func TestParseMomentXML(t *testing.T) {
	raw := `<SnsDataItem>
<TimelineObject>
  <id>123456</id><username>wxid_author</username><createTime>1787287174</createTime>
  <contentDesc>今天的朋友圈正文</contentDesc>
  <location poiName="测试地点" poiAddress="测试地址" city="杭州" latitude="30.2" longitude="120.1" />
  <ContentObject><type>1</type><title>分享标题</title><description>分享描述</description><contentUrl>https://example.com/a</contentUrl>
    <mediaList><media><id>m1</id><type>2</type><url>https://example.com/image.jpg</url><thumb>https://example.com/thumb.jpg</thumb><size width="1080" height="720" /></media></mediaList>
  </ContentObject>
</TimelineObject>
<LocalExtraInfo><nickname>测试昵称</nickname>
  <like_user_list><user_comment><username>wxid_like</username><nickname>点赞者</nickname><create_time>1787287175</create_time></user_comment></like_user_list>
  <comment_user_list><user_comment><comment_64id>9</comment_64id><username>wxid_comment</username><nickname>评论者</nickname><content>测试评论</content><create_time>1787287176</create_time></user_comment></comment_user_list>
</LocalExtraInfo></SnsDataItem>`

	moment, err := ParseMomentXML(1, "fallback", raw)
	if err != nil {
		t.Fatalf("ParseMomentXML() error = %v", err)
	}
	if moment.ID != "123456" || moment.UserName != "wxid_author" || moment.NickName != "测试昵称" {
		t.Fatalf("unexpected identity: %#v", moment)
	}
	if moment.Content != "今天的朋友圈正文" || moment.Title != "分享标题" || moment.Link != "https://example.com/a" {
		t.Fatalf("unexpected content: %#v", moment)
	}
	if len(moment.Media) != 1 || moment.Media[0].Width != "1080" || moment.Media[0].ThumbURL == "" {
		t.Fatalf("unexpected media: %#v", moment.Media)
	}
	if moment.Location == nil || moment.Location.Name != "测试地点" || moment.Location.City != "杭州" {
		t.Fatalf("unexpected location: %#v", moment.Location)
	}
	if len(moment.Likes) != 1 || len(moment.Comments) != 1 || moment.Comments[0].Content != "测试评论" {
		t.Fatalf("unexpected interactions: likes=%#v comments=%#v", moment.Likes, moment.Comments)
	}
}
