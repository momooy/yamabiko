#include "notice.h"

#include <flutter/standard_method_codec.h>
#include <roapi.h>
#include <windows.data.xml.dom.h>
#include <wrl/event.h>
#include <wrl/wrappers/corewrappers.h>

#include "utils.h"

namespace dom = ABI::Windows::Data::Xml::Dom;
namespace ui = ABI::Windows::UI::Notifications;
using ABI::Windows::Foundation::ITypedEventHandler;
using Microsoft::WRL::Callback;
using Microsoft::WRL::ComPtr;
using Microsoft::WRL::Wrappers::HString;
using Microsoft::WRL::Wrappers::HStringReference;

namespace {

constexpr wchar_t kId[] = L"AFK-in-RL.yamabiko.panel";
constexpr wchar_t kIdKey[] =
    L"Software\\Classes\\AppUserModelId\\AFK-in-RL.yamabiko.panel";

std::wstring Wide(const std::string& text) {
  const int n = MultiByteToWideChar(CP_UTF8, 0, text.data(),
                                    static_cast<int>(text.size()), nullptr, 0);
  std::wstring wide(n, L'\0');
  MultiByteToWideChar(CP_UTF8, 0, text.data(), static_cast<int>(text.size()),
                      wide.data(), n);
  return wide;
}

// The system shows a program's notifications under a name and a picture that
// it has been told.
void Introduce() {
  wchar_t path[1024];
  const DWORD n = GetModuleFileNameW(nullptr, path, ARRAYSIZE(path));
  std::wstring icon(path, n);
  icon = icon.substr(0, icon.find_last_of(L'\\')) +
         L"\\data\\flutter_assets\\assets\\icon.png";
  const std::wstring name = L"yamabiko";
  for (const auto& [value, is] :
       {std::pair{L"DisplayName", name}, std::pair{L"IconUri", icon}}) {
    RegSetKeyValueW(HKEY_CURRENT_USER, kIdKey, value, REG_SZ, is.c_str(),
                    static_cast<DWORD>((is.size() + 1) * sizeof(wchar_t)));
  }
}

// Has the window told what was pressed, or with nothing that it is not shown.
void Say(HWND window, std::wstring what) {
  auto* said = new std::wstring(std::move(what));
  if (!PostMessage(window, Notice::kPressed, 0,
                   reinterpret_cast<LPARAM>(said))) {
    delete said;
  }
}

}  // namespace

Notice::Notice(flutter::BinaryMessenger* messenger, HWND window)
    : window_(window),
      channel_(
          std::make_unique<flutter::MethodChannel<flutter::EncodableValue>>(
              messenger, "yamabiko/notice",
              &flutter::StandardMethodCodec::GetInstance())) {
  // One that a panel left which did not end as it should: nobody hears what is
  // pressed there. Where there has never been one, nothing is loaded for it.
  ComPtr<ui::IToastNotificationManagerStatics2> manager;
  ComPtr<ui::IToastNotificationHistory> left;
  if (RegGetValueW(HKEY_CURRENT_USER, kIdKey, L"DisplayName", RRF_RT_REG_SZ,
                   nullptr, nullptr, nullptr) == ERROR_SUCCESS &&
      SUCCEEDED(RoGetActivationFactory(
          HStringReference(
              RuntimeClass_Windows_UI_Notifications_ToastNotificationManager)
              .Get(),
          IID_PPV_ARGS(&manager))) &&
      SUCCEEDED(manager->get_History(&left))) {
    left->ClearWithId(HStringReference(kId).Get());
  }
  channel_->SetMethodCallHandler([this](const auto& call, auto result) {
    Hide();
    if (const auto* with =
            std::get_if<flutter::EncodableList>(call.arguments())) {
      const bool shown = Show(Wide(std::get<std::string>(with->at(0))),
                              Wide(std::get<std::string>(with->at(1))));
      Blink(!shown);
    }
    result->Success();
  });
}

Notice::~Notice() { Hide(); }

void Notice::Pressed(LPARAM what) {
  const std::unique_ptr<std::wstring> said(
      reinterpret_cast<std::wstring*>(what));
  if (said->empty()) {
    toast_ = nullptr;
    Blink(true);
    return;
  }
  channel_->InvokeMethod("pressed", std::make_unique<flutter::EncodableValue>(
                                        Utf8FromUtf16(said->c_str())));
}

void Notice::Blink(bool alone) {
  if (alone && !IsWindowVisible(window_)) {
    ShowWindow(window_, SW_SHOWMINNOACTIVE);
  }
  if (IsWindowVisible(window_)) {
    FLASHWINFO how{sizeof(how), window_, FLASHW_TRAY | FLASHW_TIMERNOFG, 0, 0};
    FlashWindowEx(&how);
  }
}

bool Notice::Show(const std::wstring& xml, const std::wstring& aside) {
  ComPtr<IInspectable> made;
  ComPtr<dom::IXmlDocumentIO> text;
  ComPtr<dom::IXmlDocument> document;
  if (FAILED(RoActivateInstance(
          HStringReference(RuntimeClass_Windows_Data_Xml_Dom_XmlDocument)
              .Get(),
          &made)) ||
      FAILED(made.As(&text)) || FAILED(made.As(&document)) ||
      FAILED(text->LoadXml(
          HStringReference(xml.c_str(), static_cast<UINT>(xml.size()))
              .Get()))) {
    return false;
  }
  ComPtr<ui::IToastNotificationManagerStatics> manager;
  ComPtr<ui::IToastNotificationFactory> factory;
  if (FAILED(RoGetActivationFactory(
          HStringReference(
              RuntimeClass_Windows_UI_Notifications_ToastNotificationManager)
              .Get(),
          IID_PPV_ARGS(&manager))) ||
      FAILED(RoGetActivationFactory(
          HStringReference(
              RuntimeClass_Windows_UI_Notifications_ToastNotification)
              .Get(),
          IID_PPV_ARGS(&factory)))) {
    return false;
  }
  Introduce();
  ComPtr<ui::IToastNotifier> notifier;
  ComPtr<ui::IToastNotification> shown;
  if (FAILED(manager->CreateToastNotifierWithId(HStringReference(kId).Get(),
                                                &notifier)) ||
      FAILED(factory->CreateToastNotification(document.Get(), &shown))) {
    return false;
  }
  EventRegistrationToken token;
  const HWND window = window_;
  shown->add_Activated(
      Callback<
          ITypedEventHandler<ui::ToastNotification*, IInspectable*>>(
          [window](ui::IToastNotification*, IInspectable* with) {
            ComPtr<ui::IToastActivatedEventArgs> args;
            HString what;
            if (with && SUCCEEDED(with->QueryInterface(IID_PPV_ARGS(&args))) &&
                SUCCEEDED(args->get_Arguments(what.GetAddressOf()))) {
              Say(window, what.GetRawBuffer(nullptr));
            }
            return S_OK;
          })
          .Get(),
      &token);
  shown->add_Dismissed(
      Callback<ITypedEventHandler<ui::ToastNotification*,
                                  ui::ToastDismissedEventArgs*>>(
          [window, aside](ui::IToastNotification*,
                          ui::IToastDismissedEventArgs* with) {
            ui::ToastDismissalReason why;
            if (SUCCEEDED(with->get_Reason(&why)) &&
                why == ui::ToastDismissalReason_UserCanceled) {
              Say(window, aside);
            }
            return S_OK;
          })
          .Get(),
      &token);
  // As where whoever is here has turned them off.
  shown->add_Failed(
      Callback<ITypedEventHandler<ui::ToastNotification*,
                                  ui::ToastFailedEventArgs*>>(
          [window](ui::IToastNotification*, ui::IToastFailedEventArgs*) {
            Say(window, L"");
            return S_OK;
          })
          .Get(),
      &token);
  if (FAILED(notifier->Show(shown.Get()))) {
    return false;
  }
  notifier_ = notifier;
  toast_ = shown;
  return true;
}

void Notice::Hide() {
  if (toast_) {
    notifier_->Hide(toast_.Get());
    toast_ = nullptr;
  }
  FLASHWINFO how{sizeof(how), window_, FLASHW_STOP, 0, 0};
  FlashWindowEx(&how);
}
