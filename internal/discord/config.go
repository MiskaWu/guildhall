package discord

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	_ "time/tzdata" // 部署的映像裡不一定有時區資料
)

// Config 是能從哪裡收錄。
type Config struct {
	Channels []Channel `yaml:"channels"`
	// TimeZone 決定「訊息送出那天」是哪一天，例如 Asia/Taipei。一定要明寫：沒寫就用 UTC 的話，早上八點前的訊息會記成前一天。
	TimeZone string `yaml:"time_zone"`
}

// Channel 是一個允許收錄的頻道，以及收進去之後哪個群組看得到。
type Channel struct {
	ID    string `yaml:"id"`
	Group string `yaml:"group"`
	// Name 是記在分享裡的頻道名稱，選填。沒寫就記 Discord 當下的名稱；討論串只帶得出上層頻道的 ID，
	// 所以沒寫時記的是討論串自己的名稱。
	Name string `yaml:"name"`
}

var snowflake = regexp.MustCompile(`^[0-9]{15,20}$`)

// Rules 是檢查過的 Config。
type Rules struct {
	channels map[string]Channel // 以頻道 ID 為鍵
	zone     *time.Location
}

func (c Config) Rules() (*Rules, error) {
	if c.TimeZone == "" {
		return nil, errors.New("discord.time_zone 必須明寫，例如 Asia/Taipei")
	}
	zone, err := time.LoadLocation(c.TimeZone)
	if err != nil {
		return nil, fmt.Errorf("discord.time_zone: %w", err)
	}
	r := &Rules{channels: map[string]Channel{}, zone: zone}
	for i, ch := range c.Channels {
		switch {
		case !snowflake.MatchString(ch.ID):
			return nil, fmt.Errorf("discord.channels[%d].id 必須是頻道 ID（15 到 20 位數字），實際為 %q", i, ch.ID)
		case strings.TrimSpace(ch.Group) == "":
			return nil, fmt.Errorf("discord.channels[%d]：group 要填，它決定誰看得到收進來的東西", i)
		case r.channels[ch.ID].ID != "":
			return nil, fmt.Errorf("discord.channels：頻道 %s 重複，一個頻道只能對一個群組", ch.ID)
		}
		r.channels[ch.ID] = ch
	}
	return r, nil
}

// channel 回傳這個地方照哪一個頻道的設定收，Name 一定有值；不准收時回 ErrPlace。
func (r *Rules) channel(p Place) (Channel, error) {
	id := p.ID
	switch p.Type {
	case privateThread:
		return Channel{}, ErrPlace
	case announcementThread, publicThread:
		id = p.ParentID
	}
	ch, ok := r.channels[id]
	if !ok || p.Guild == "" {
		return Channel{}, ErrPlace
	}
	if ch.Name == "" {
		ch.Name = p.Name
	}
	return ch, nil
}
