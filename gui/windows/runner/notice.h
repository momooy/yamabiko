#ifndef RUNNER_NOTICE_H_
#define RUNNER_NOTICE_H_

#include <flutter/binary_messenger.h>
#include <flutter/encodable_value.h>
#include <flutter/method_channel.h>
#include <windows.h>
#include <windows.ui.notifications.h>
#include <wrl/client.h>

#include <memory>
#include <string>

// What the panel asks whoever is at this computer while its window is not in
// front (lib/notice.dart): a notification of the system's, one at a time.
class Notice {
 public:
  // The message that has what was pressed: a thread of the system's says it.
  static constexpr UINT kPressed = WM_APP + 41;

  Notice(flutter::BinaryMessenger* messenger, HWND window);
  ~Notice();

  // Hands on what kPressed came with.
  void Pressed(LPARAM what);

 private:
  // Shows [xml], and has the window told [aside] where that is put aside.
  bool Show(const std::wstring& xml, const std::wstring& aside);

  // Has the window's button in the taskbar blink until it is in front. With
  // nothing else to be seen it has one even if it is behind the tray.
  void Blink(bool alone);
  void Hide();

  HWND window_;
  std::unique_ptr<flutter::MethodChannel<flutter::EncodableValue>> channel_;
  Microsoft::WRL::ComPtr<ABI::Windows::UI::Notifications::IToastNotifier>
      notifier_;
  Microsoft::WRL::ComPtr<ABI::Windows::UI::Notifications::IToastNotification>
      toast_;
};

#endif  // RUNNER_NOTICE_H_
