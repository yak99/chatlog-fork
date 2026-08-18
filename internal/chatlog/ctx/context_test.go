package ctx

import (
	"testing"

	"github.com/sjzar/chatlog/internal/chatlog/conf"
)

func TestSwitchHistoryRestoresAutoDecrypt(t *testing.T) {
	c := &Context{
		History: map[string]conf.ProcessConfig{
			"enabled": {
				Account:     "enabled",
				AutoDecrypt: true,
			},
			"disabled": {
				Account:     "disabled",
				AutoDecrypt: false,
			},
		},
	}

	c.SwitchHistory("enabled")
	if !c.AutoDecrypt {
		t.Fatal("期望恢复已开启的自动解密状态")
	}

	c.SwitchHistory("disabled")
	if c.AutoDecrypt {
		t.Fatal("期望恢复已关闭的自动解密状态")
	}

	c.SwitchHistory("missing")
	if c.AutoDecrypt {
		t.Fatal("不存在的账号应使用关闭状态")
	}
}
