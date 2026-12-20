package rt

var localeDisplayNames = map[string][2]string{
	"ar": {"Arabic", "العربية"}, "bn": {"Bangla", "বাংলা"}, "cs": {"Czech", "čeština"},
	"da": {"Danish", "dansk"}, "de": {"German", "Deutsch"}, "el": {"Greek", "Ελληνικά"},
	"en": {"English", "English"}, "es": {"Spanish", "español"}, "fa": {"Persian", "فارسی"},
	"fi": {"Finnish", "suomi"}, "fr": {"French", "français"}, "he": {"Hebrew", "עברית"},
	"hi": {"Hindi", "हिन्दी"}, "hu": {"Hungarian", "magyar"}, "id": {"Indonesian", "Indonesia"},
	"it": {"Italian", "italiano"}, "ja": {"Japanese", "日本語"}, "ko": {"Korean", "한국어"},
	"ms": {"Malay", "Melayu"}, "nl": {"Dutch", "Nederlands"}, "no": {"Norwegian", "norsk"},
	"pl": {"Polish", "polski"}, "pt": {"Portuguese", "português"}, "ro": {"Romanian", "română"},
	"ru": {"Russian", "русский"}, "sr": {"Serbian", "српски"}, "sv": {"Swedish", "svenska"},
	"th": {"Thai", "ไทย"}, "tr": {"Turkish", "Türkçe"}, "uk": {"Ukrainian", "українська"},
	"vi": {"Vietnamese", "Tiếng Việt"}, "yi": {"Yiddish", "ייִדיש"}, "zh": {"Chinese", "中文"},
}

var localeTranslatedNames = map[string]map[string]string{
	"de":      {"en": "Englisch", "es": "Spanisch", "fr": "Französisch", "it": "Italienisch", "ja": "Japanisch", "ko": "Koreanisch", "pt": "Portugiesisch", "ru": "Russisch", "zh": "Chinesisch"},
	"es":      {"de": "alemán", "en": "inglés", "fr": "francés", "it": "italiano", "ja": "japonés", "ko": "coreano", "pt": "portugués", "ru": "ruso", "zh": "chino"},
	"fr":      {"de": "allemand", "en": "anglais", "es": "espagnol", "it": "italien", "ja": "japonais", "ko": "coréen", "pt": "portugais", "ru": "russe", "zh": "chinois"},
	"ja":      {"de": "ドイツ語", "en": "英語", "es": "スペイン語", "fr": "フランス語", "it": "イタリア語", "ko": "韓国語", "pt": "ポルトガル語", "ru": "ロシア語", "zh": "中国語"},
	"zh":      {"de": "德语", "en": "英语", "es": "西班牙语", "fr": "法语", "it": "意大利语", "ja": "日语", "ko": "韩语", "pt": "葡萄牙语", "ru": "俄语"},
	"zh-Hant": {"de": "德文", "en": "英文", "es": "西班牙文", "fr": "法文", "it": "義大利文", "ja": "日文", "ko": "韓文", "pt": "葡萄牙文", "ru": "俄文"},
}

func displayLanguage(language string, display localeValue) string {
	names, supported := localeDisplayNames[language]
	if !supported {
		return language
	}
	if language == display.language {
		return names[1]
	}
	target := display.language
	if target == "zh" && (display.script == "Hant" || display.script == "" && (display.region == "TW" || display.region == "HK" || display.region == "MO")) {
		target = "zh-Hant"
	}
	if translated := localeTranslatedNames[target][language]; translated != "" {
		return translated
	}
	return names[0]
}
