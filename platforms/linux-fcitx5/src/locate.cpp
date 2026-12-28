#include "locate.h"
#if defined(ZC_FLATPAK) && ZC_FLATPAK
#include "flatpak_env.h"
#endif

#include <cstdlib>
#include <fstream>
#include <sstream>
#include <sys/stat.h>

#include <nlohmann/json.hpp>

namespace zuin {

namespace {

bool executable(const std::string &path) {
    struct stat st;
    return !path.empty() && ::stat(path.c_str(), &st) == 0 && S_ISREG(st.st_mode) && (st.st_mode & 0111);
}

} // namespace

InstallDirs defaultInstallDirs() {
#if defined(ZC_FLATPAK) && ZC_FLATPAK
    const auto mode = flatpakEnv().mode;
    if (mode == FlatpakMode::Extension) { return {"", ZC_FLATPAK_BIN, ZC_SYSTEM_DATADIR}; }
    if (mode == FlatpakMode::Invalid) { return {}; }
#endif
    const char *home = std::getenv("HOME");
    return {home ? home : "", ZC_SYSTEM_LIBEXECDIR, ZC_SYSTEM_DATADIR};
}

ServerCommand locateServer(const InstallDirs &dirs) {
#if defined(ZC_FLATPAK) && ZC_FLATPAK
    // 沙盒內只執行擴充套件的啟動腳本，不往家目錄或 PATH 找。
    const auto mode = flatpakEnv().mode;
    if (mode == FlatpakMode::Extension) {
        return {ZC_FLATPAK_BIN "/0c-server", {"-data", ZC_SYSTEM_DATADIR "/data"}};
    }
    if (mode == FlatpakMode::Invalid) { return {}; }
#endif
    if (!dirs.home.empty()) {
        std::string personal = dirs.home + "/.local/bin/" ZC_PRODUCT_ID "-server";
        if (executable(personal)) { return {personal, {}}; }
    }
    if (!dirs.libexec.empty()) {
        std::string system = dirs.libexec + "/" ZC_PRODUCT_ID "-server";
        if (executable(system)) { return {system, {"-data", dirs.data + "/data"}}; }
    }
    return {ZC_PRODUCT_ID "-server", {}};
}

std::string locateUpdater(const InstallDirs &dirs) {
#if defined(ZC_FLATPAK) && ZC_FLATPAK
    const auto mode = flatpakEnv().mode;
    if (mode == FlatpakMode::Extension) { return ZC_FLATPAK_BIN "/0c-update"; }
    if (mode == FlatpakMode::Invalid) { return {}; }
#endif
    const std::string stable = dirs.home + "/" ZC_PRODUCT_LINUX_DATA "/bin/" ZC_PRODUCT_ID "-update";
    for (const auto &p : {stable, dirs.home + "/.local/bin/" ZC_PRODUCT_ID "-update"}) {
        if (!dirs.home.empty() && executable(p)) { return p; }
    }
    if (!dirs.libexec.empty() && executable(dirs.libexec + "/" ZC_PRODUCT_ID "-update")) { return dirs.libexec + "/" ZC_PRODUCT_ID "-update"; }
    return stable;
}

bool packageManaged(const InstallDirs &dirs) {
    if (dirs.libexec.empty() || locateUpdater(dirs) != dirs.libexec + "/" ZC_PRODUCT_ID "-update") { return false; }
    std::ifstream in(dirs.data + "/distribution.json");
    if (!in) { return false; }
    std::stringstream text;
    text << in.rdbuf();
    auto j = nlohmann::json::parse(text.str(), nullptr, false);
    if (!j.is_object()) { return false; }
    auto schema = j.find("schema");
    auto updates = j.find("updates");
    if (schema == j.end() || !schema->is_number_integer() || schema->get<int>() != 1 || updates == j.end() || !updates->is_string()) {
        return false;
    }
    std::string u = updates->get<std::string>();
    const auto first = u.find_first_not_of(" \t\r\n");
    const auto last = u.find_last_not_of(" \t\r\n");
    return first != std::string::npos && u.substr(first, last - first + 1) == "package-manager";
}

} // namespace zuin
