// Windows 启动诊断（2026-11-29 对照 Venera-Next 50fa6124 移植，GPL-3.0）。
//
// 启动阶段 / 运行平台 / 原生异常落到磁盘——Dart 侧起不来时（引擎崩溃、插件
// 加载失败、显卡驱动问题）也有据可查。日志目录与 Dart 的
// getApplicationSupportDirectory() 一致（%APPDATA%\com.rinnki.mimao\mimao），
// 文件：windows-startup.log（128KB 轮转）与 windows-startup-crash.log。

#ifndef RUNNER_STARTUP_LOG_H_
#define RUNNER_STARTUP_LOG_H_

#include <windows.h>

#include <string>

constexpr DWORD kStartupLogMaxBytes = 128 * 1024;

// Startup diagnostics must work before the Dart application is initialized.
void InitializeWindowsStartupLog(const std::wstring& directory = {});
void ShutdownWindowsStartupLog();
void LogWindowsStartup(const char* event, DWORD error = ERROR_SUCCESS);

// Stage names must be string literals: the exception path retains their address.
void LogWindowsStartupStage(const char* stage);
void LogWindowsStartupPlatform();

// Record an escaping main-thread fault without handling it or suppressing WER.
LONG LogWindowsStartupException(EXCEPTION_POINTERS* exception) noexcept;

// The caller supplies a directory so file rotation can be tested in isolation.
bool WriteWindowsStartupLog(const std::wstring& directory, const char* event,
                            DWORD error = ERROR_SUCCESS);

#endif  // RUNNER_STARTUP_LOG_H_
