package notify

// texts are the words of the messages in one language.
type texts struct {
	offline, online, restart string // %s: the panel; restart also has a reason
	mainsOn, mainsOff        string
	test, more, tooMany      string
	faults                   map[string]string // reasons of a restart that are worth a message
}

var words = map[string]texts{
	"uk": {
		offline: "%s: кубик не відповідає", online: "%s: кубик знову на зв'язку", restart: "%s: кубик перезапустився, %s",
		mainsOn: "Світло з'явилося", mainsOff: "Світло зникло",
		test: "сповіщення працюють", more: "і ще %d", tooMany: "Забагато повідомлень: наступні будуть пізніше, протягом години.",
		faults: map[string]string{"crash": "збій програми", "frozen": "він завис", "after-crash": "повернення після збою",
			"low-power": "просіла напруга живлення", "wifi-stuck": "роутер перестав йому відповідати"},
	},
	"ru": {
		offline: "%s: кубик не отвечает", online: "%s: кубик снова на связи", restart: "%s: кубик перезапустился, %s",
		mainsOn: "Свет появился", mainsOff: "Свет пропал",
		test: "уведомления работают", more: "и ещё %d", tooMany: "Слишком много сообщений: следующие придут позже, в течение часа.",
		faults: map[string]string{"crash": "сбой программы", "frozen": "он завис", "after-crash": "возврат после сбоя",
			"low-power": "просело напряжение питания", "wifi-stuck": "роутер перестал ему отвечать"},
	},
	"en": {
		offline: "%s: the panel does not answer", online: "%s: the panel is back", restart: "%s: the panel started again, %s",
		mainsOn: "The power is back", mainsOff: "The power is off",
		test: "messages work", more: "and %d more", tooMany: "Too many messages: the next ones come later, within an hour.",
		faults: map[string]string{"crash": "a program error", "frozen": "it was stuck", "after-crash": "back after an error",
			"low-power": "its supply voltage dropped", "wifi-stuck": "the router stopped answering it"},
	},
}
