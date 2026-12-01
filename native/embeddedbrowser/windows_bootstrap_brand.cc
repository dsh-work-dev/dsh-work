#include <windows.h>

#include <cstdio>
#include <cwchar>

// The pinned CEF bootstrap has one en-US version resource at ID 1.
constexpr WORD kEnglishUS = MAKELANGID(LANG_ENGLISH, SUBLANG_ENGLISH_US);

int fail(const wchar_t* operation, DWORD error) {
  std::fwprintf(stderr, L"%ls: Windows error %lu\n", operation, error);
  return 1;
}

int wmain(int argc, wchar_t** argv) {
  if (argc != 2)
    return fail(L"expected a staged CEF bootstrap path", ERROR_INVALID_PARAMETER);

  // The SDK image is mapped as data, so none of its code executes here.
  HMODULE sdk = LoadLibraryExW(argv[1], nullptr, LOAD_LIBRARY_AS_DATAFILE);
  if (!sdk)
    return fail(L"open staged CEF bootstrap", GetLastError());
  const auto type = MAKEINTRESOURCEW(16);  // RT_VERSION
  const auto name = MAKEINTRESOURCEW(1);
  const HRSRC old = FindResourceExW(sdk, type, name, kEnglishUS);
  const DWORD find_error = GetLastError();
  FreeLibrary(sdk);
  if (!old)
    return fail(L"find pinned CEF version resource", find_error);

  HMODULE self = GetModuleHandleW(nullptr);
  HRSRC version = FindResourceExW(self, type, name, kEnglishUS);
  if (!version)
    return fail(L"find DSH Work version resource", GetLastError());
  HGLOBAL loaded = LoadResource(self, version);
  if (!loaded)
    return fail(L"load DSH Work version resource", GetLastError());
  void* data = LockResource(loaded);
  DWORD length = SizeofResource(self, version);
  if (!data || !length)
    return fail(L"read DSH Work version resource", ERROR_RESOURCE_DATA_NOT_FOUND);

  HANDLE update = BeginUpdateResourceW(argv[1], FALSE);
  if (!update)
    return fail(L"open staged CEF resources for update", GetLastError());
  if (!UpdateResourceW(update, type, name, kEnglishUS, data, length)) {
    const DWORD error = GetLastError();
    EndUpdateResourceW(update, TRUE);
    return fail(L"replace CEF bootstrap version resource", error);
  }
  if (!EndUpdateResourceW(update, FALSE))
    return fail(L"write branded CEF bootstrap", GetLastError());
  return 0;
}
