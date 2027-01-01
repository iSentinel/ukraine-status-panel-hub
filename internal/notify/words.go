package notify

// texts are the words of the messages in one language.
type texts struct {
	online, restart     string // %s: the panel; restart also has a reason
	mainsOn, mainsOff   string
	plan                string // %s: its start and its end
	test, more, tooMany string
	lost                map[string]string // why the Hub has no status of a panel (fleet.reasonOf)
	faults              map[string]string // reasons of a restart that are worth a message
}

var words = map[string]texts{
	"uk": {
		online: "%s: стан кубика знову відомий", restart: "%s: кубик перезапустився, %s",
		mainsOn: "Світло з'явилося", mainsOff: "Світло зникло", plan: "За графіком скоро вимкнення, з %s до %s",
		test: "сповіщення працюють", more: "і ще %d", tooMany: "Забагато повідомлень: наступні будуть пізніше, протягом години.",
		lost: map[string]string{"no-answer": "кубик не відповідає", "login": "кубик відповідає, але пароль його сторінки в Hub не вказано або він неправильний",
			"busy": "кубик відповідає, але йому бракує пам'яті, щоб надіслати свій стан", "refused": "кубик відхиляє запити Hub",
			"bad-answer": "за адресою кубика приходить незрозуміла відповідь"},
		faults: map[string]string{"crash": "збій програми", "frozen": "він завис", "after-crash": "повернення після збою",
			"low-power": "просіла напруга живлення", "wifi-stuck": "роутер перестав йому відповідати"},
	},
	"ru": {
		online: "%s: состояние кубика снова известно", restart: "%s: кубик перезапустился, %s",
		mainsOn: "Свет появился", mainsOff: "Свет пропал", plan: "По графику скоро отключение, с %s до %s",
		test: "уведомления работают", more: "и ещё %d", tooMany: "Слишком много сообщений: следующие придут позже, в течение часа.",
		lost: map[string]string{"no-answer": "кубик не отвечает", "login": "кубик отвечает, но пароль его страницы в Hub не указан или неправильный",
			"busy": "кубик отвечает, но ему не хватает памяти, чтобы прислать своё состояние", "refused": "кубик отклоняет запросы Hub",
			"bad-answer": "по адресу кубика приходит непонятный ответ"},
		faults: map[string]string{"crash": "сбой программы", "frozen": "он завис", "after-crash": "возврат после сбоя",
			"low-power": "просело напряжение питания", "wifi-stuck": "роутер перестал ему отвечать"},
	},
	"en": {
		online: "%s: the status of the panel is available again", restart: "%s: the panel started again, %s",
		mainsOn: "The power is back", mainsOff: "The power is off", plan: "An outage is planned soon, from %s to %s",
		test: "messages work", more: "and %d more", tooMany: "Too many messages: the next ones come later, within an hour.",
		lost: map[string]string{"no-answer": "the panel does not answer", "login": "the panel answers, but its web password is missing in the Hub or wrong",
			"busy": "the panel answers, but is too short of memory to send its status", "refused": "the panel refuses the requests of the Hub",
			"bad-answer": "the answer from the address of the panel makes no sense"},
		faults: map[string]string{"crash": "a program error", "frozen": "it was stuck", "after-crash": "back after an error",
			"low-power": "its supply voltage dropped", "wifi-stuck": "the router stopped answering it"},
	},
}
