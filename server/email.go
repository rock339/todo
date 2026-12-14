package main

import "log"

// EmailSender is the pluggable outbound email channel. The default implementation
// only writes the verification link to the server log, so the product is usable
// without SMTP. Replace it with an SMTP/API sender in production.
type EmailSender interface {
	SendVerification(to, link string) error
}

// LogEmailSender logs the verification link.
type LogEmailSender struct{}

func (LogEmailSender) SendVerification(to, link string) error {
	log.Printf("邮箱验证链接（未配置邮件发送器，仅打印日志）：to=%s link=%s", to, link)
	return nil
}
