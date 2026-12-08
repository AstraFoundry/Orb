package application

import "testing"

func TestPhraseAndUserText(t *testing.T) {
	if Phrase(English, "No language model is connected.", "还没有连接语言模型。") != "No language model is connected." {
		t.Fatal("english")
	}
	if Phrase(SimplifiedChinese, "Language models cannot be set up here.", "这里还不能设置语言模型。") != "这里还不能设置语言模型。" {
		t.Fatal("chinese")
	}
	if UserText(SimplifiedChinese, "No language model is connected.") != "还没有连接语言模型。" {
		t.Fatal("known sentence")
	}
	if UserText(SimplifiedChinese, "还没有连接语言模型。") != "还没有连接语言模型。" {
		t.Fatal("already chinese")
	}
	if UserText(English, "No language model is connected.") != "No language model is connected." {
		t.Fatal("english passthrough")
	}
}
