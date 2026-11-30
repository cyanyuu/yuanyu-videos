export function toIntlLocale(language?: string) {
    if (language === "zhCN" || language === "zh") return "zh-CN";
    if (language === "zhTW") return "zh-TW";
    try { return Intl.getCanonicalLocales(language || "zh-CN")[0] || "zh-CN"; }
    catch { return "zh-CN"; }
}
