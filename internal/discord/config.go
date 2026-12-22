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
}

var snowflake = regexp.MustCompile(`^[0-9]{15,20}$`)

// Rules 是檢查過的 Config。
type Rules struct {
	groups map[string]string // 頻道 ID → 群組 ID
	zone   *time.Location
}

func (c Config) Rules() (*Rules, error) {
	if c.TimeZone == "" {
		return nil, errors.New("discord.time_zone 必須明寫，例如 Asia/Taipei")
	}
	zone, err := time.LoadLocation(c.TimeZone)
	if err != nil {
		return nil, fmt.Errorf("discord.time_zone: %w", err)
	}
	r := &Rules{groups: map[string]string{}, zone: zone}
	for i, ch := range c.Channels {
		switch {
		case !snowflake.MatchString(ch.ID):
			return nil, fmt.Errorf("discord.channels[%d].id 必須是頻道 ID（15 到 20 位數字），實際為 %q", i, ch.ID)
		case strings.TrimSpace(ch.Group) == "":
			return nil, fmt.Errorf("discord.channels[%d]：group 要填，它決定誰看得到收進來的東西", i)
		case r.groups[ch.ID] != "":
			return nil, fmt.Errorf("discord.channels：頻道 %s 重複，一個頻道只能對一個群組", ch.ID)
		}
		r.groups[ch.ID] = ch.Group
	}
	return r, nil
}

// group 回傳這個地方收進來的東西給哪個群組；不准收時回 ErrPlace。
func (r *Rules) group(p Place) (string, error) {
	id := p.ID
	switch p.Type {
	case privateThread:
		return "", ErrPlace
	case announcementThread, publicThread:
		id = p.ParentID
	}
	if g := r.groups[id]; g != "" && p.Guild != "" {
		return g, nil
	}
	return "", ErrPlace
}
