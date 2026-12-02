package ui

import (
	"testing"

	"github.com/zero-agentic/automan/cmd/automan/locales"
)

// shotStores is the sample table of the New batch task screenshots, in each
// language.
var shotStores = map[string]string{
	"en": "Name,City,Region,Token\nNorth Gate,Shanghai,East,tok_9f2a71c4\nOld Port,Qingdao,East,tok_51be09d2\nLake View,Hangzhou,East,tok_c77a3e18\nSouth Pier,Shenzhen,South,tok_08d4aa6f\nRiver Mall,Chengdu,West,tok_7a1c92be\n",
	"zh": "门店,城市,区域,令牌\n北门店,上海,华东,tok_9f2a71c4\n老港店,青岛,华东,tok_51be09d2\n湖景店,杭州,华东,tok_c77a3e18\n南码头店,深圳,华南,tok_08d4aa6f\n河畔店,成都,西南,tok_7a1c92be\n",
	"ja": "店舗,都市,地域,トークン\n北門店,上海,東日本,tok_9f2a71c4\n古港店,青島,東日本,tok_51be09d2\n湖畔店,杭州,東日本,tok_c77a3e18\n南埠頭店,深圳,南日本,tok_08d4aa6f\n河畔店,成都,西日本,tok_7a1c92be\n",
}

// shotStoresName is the sample dataset's name, in each language.
var shotStoresName = map[string]string{"en": "Store addresses", "zh": "门店地址", "ja": "店舗の住所"}

// TestNewJobScreenshots writes the New batch task form, empty and filled, and
// the list of templates, in each language and theme.
func TestNewJobScreenshots(t *testing.T) {
	shot := shotWriter(t)
	for _, lang := range testLanguages() {
		for _, dark := range []bool{false, true} {
			theme := "light"
			if dark {
				theme = "dark"
			}
			name := func(what string) string { return "newjob-" + what + "-" + theme + "-" + langShort(lang) + ".png" }
			ta, fp, _ := newAskApp(t, true, true)
			tt := shotTester(t, ta, lang, dark, 1280, 820)
			text := shotStores[langShort(lang)]
			info := saveDataset(t, fp, shotStoresName[langShort(lang)], text)
			ta.page = pageTasks
			tt.Frame()
			ta.openJobForm()
			tt.Frame()
			tt.Frame()
			shot(tt, name("empty"))

			city := info.Columns[1].Name
			ta.nj.steps = map[string][]string{
				"en": {"Open the Dinely app", "Search for {{" + city + "}} and open the first store", "Take a screenshot of the store page"},
				"zh": {"打开 Dinely 应用", "搜索 {{" + city + "}} 并打开第一家店", "给店铺页面截图"},
				"ja": {"Dinely アプリを開く", "{{" + city + "}} を検索して最初の店舗を開く", "店舗ページのスクリーンショットを撮る"},
			}[langShort(lang)]
			ta.nj.focus = -1
			ta.chooseJobDataset(info.ID)
			ta.nj.phones = []string{ta.devices[0].Info.ID}
			ta.nj.robin = true
			ta.nj.retry = 1
			tt.Frame()
			tt.Frame()
			shot(tt, name("filled"))

			tall := shotTester(t, ta, lang, dark, 1280, 1500)
			tall.Frame()
			tall.Frame()
			shot(tall, name("tall"))

			ta.nj.errs = jobErrs{steps: locales.JobsErrUnknownVariable("Nope"), phones: locales.JobsErrNoPhones()}
			tt.Frame()
			shot(tt, name("errors"))
		}
	}
}
