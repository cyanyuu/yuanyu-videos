import i18n from "i18next";
import { initReactI18next } from "react-i18next";
import LanguageDetector from "i18next-browser-languagedetector";
import en from "../i18n/locales/en.json";
import zh from "../i18n/locales/zh.json";
import zhTW from "../i18n/locales/zh-TW.json";
import fr from "../i18n/locales/fr.json";
import ru from "../i18n/locales/ru.json";
import ja from "../i18n/locales/ja.json";
import vi from "../i18n/locales/vi.json";

void i18n.use(LanguageDetector).use(initReactI18next).init({
    resources: { en: { translation: en }, zh: { translation: zh }, "zh-TW": { translation: zhTW }, fr: { translation: fr }, ru: { translation: ru }, ja: { translation: ja }, vi: { translation: vi } },
    fallbackLng: "zh", supportedLngs: ["en", "zh", "zh-TW", "fr", "ru", "ja", "vi"],
    keySeparator: false, nsSeparator: false, interpolation: { escapeValue: false },
    detection: { order: ["localStorage"], caches: ["localStorage"] },
});
export { useTranslation } from "react-i18next";
