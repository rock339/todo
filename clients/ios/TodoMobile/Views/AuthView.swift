import SwiftUI

struct AuthView: View {
    @EnvironmentObject private var store: AppStore
    @State private var email = ""
    @State private var password = ""
    @State private var registerMode = false

    var body: some View {
        ScrollView {
            VStack(spacing: DS.Space.x3) {
                Spacer(minLength: DS.Space.x12)

                Text("待办")
                    .font(DS.Fonts.display)
                    .foregroundStyle(DS.Colors.textPrimary)
                Text("离线优先，登录后多设备增量同步")
                    .font(DS.Fonts.body)
                    .foregroundStyle(DS.Colors.textSecondary)

                Spacer(minLength: DS.Space.x6)

                TextField("邮箱", text: $email)
                    .textContentType(.emailAddress)
                    .keyboardType(.emailAddress)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .padding(DS.Space.x3)
                    .background(DS.Colors.surface)
                    .overlay(
                        RoundedRectangle(cornerRadius: DS.Radius.r2)
                            .stroke(DS.Colors.borderStrong, lineWidth: DS.Size.divider)
                    )
                    .accessibilityIdentifier("auth-email")

                SecureField("密码（至少 8 位）", text: $password)
                    .textContentType(.password)
                    .padding(DS.Space.x3)
                    .background(DS.Colors.surface)
                    .overlay(
                        RoundedRectangle(cornerRadius: DS.Radius.r2)
                            .stroke(DS.Colors.borderStrong, lineWidth: DS.Size.divider)
                    )
                    .accessibilityIdentifier("auth-password")

                if let error = store.authError {
                    Text(error)
                        .font(DS.Fonts.caption)
                        .foregroundStyle(DS.Colors.danger)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }

                Button {
                    Task { await submit() }
                } label: {
                    Group {
                        if store.authBusy {
                            ProgressView().tint(DS.Colors.onAccent)
                        } else {
                            Text(registerMode ? "注册并登录" : "登录")
                                .font(DS.Fonts.subtitle)
                        }
                    }
                    .frame(maxWidth: .infinity, minHeight: DS.Size.hitArea)
                }
                .background(store.authBusy ? DS.Colors.textMuted : DS.Colors.accent)
                .foregroundStyle(DS.Colors.onAccent)
                .clipShape(RoundedRectangle(cornerRadius: DS.Radius.r2))
                .disabled(store.authBusy)
                .accessibilityIdentifier("auth-submit")

                Button(registerMode ? "已有账号？去登录" : "没有账号？注册一个") {
                    registerMode.toggle()
                    store.clearAuthError()
                }
                .font(DS.Fonts.body)
                .foregroundStyle(DS.Colors.accent)
                .frame(minHeight: DS.Size.hitArea)

                Button("先离线使用") {
                    store.continueOffline()
                }
                .font(DS.Fonts.body)
                .foregroundStyle(DS.Colors.textSecondary)
                .frame(maxWidth: .infinity, minHeight: DS.Size.hitArea)
                .overlay(
                    RoundedRectangle(cornerRadius: DS.Radius.r2)
                        .stroke(DS.Colors.borderStrong, lineWidth: DS.Size.divider)
                )

                Spacer(minLength: DS.Space.x12)
            }
            .padding(.horizontal, DS.Space.x4)
        }
        .background(DS.Colors.bgBase)
        .scrollDismissesKeyboard(.interactively)
    }

    private func submit() async {
        if registerMode {
            await store.register(email: email, password: password)
        } else {
            await store.login(email: email, password: password)
        }
    }
}

#Preview {
    AuthView().environmentObject(AppStore())
}
