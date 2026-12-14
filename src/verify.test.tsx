// @vitest-environment jsdom
import '@testing-library/jest-dom/vitest';
import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { VerifyEmailView } from './VerifyEmailView';

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

describe('邮箱验证落地页', () => {
  beforeEach(() => {
    localStorage.clear();
    window.history.replaceState({}, '', '/verify?token=good-token');
  });

  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
  });

  it('有效 token 验证成功后展示结果', async () => {
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      void input;
      return jsonResponse({
        user: {
          id: 'u2',
          email: 'user@example.com',
          role: 'user',
          displayName: '',
          disabled: false,
          emailVerified: true,
          createdAt: 1,
        },
      });
    });
    vi.stubGlobal('fetch', fetchMock);

    render(<VerifyEmailView />);

    expect(await screen.findByRole('heading', { name: '验证成功' })).toBeInTheDocument();
    expect(screen.getByText(/user@example.com 已验证/)).toBeInTheDocument();
    const call = fetchMock.mock.calls[0];
    expect(String(call[0])).toContain('/api/auth/verify-email');
  });

  it('无效 token 展示失败原因', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => jsonResponse({ error: '验证链接无效或已过期', code: 'NOT_FOUND' }, 404)),
    );
    render(<VerifyEmailView />);
    expect(await screen.findByRole('heading', { name: '验证失败' })).toBeInTheDocument();
    expect(screen.getByText('验证链接无效或已过期')).toBeInTheDocument();
  });

  it('缺少 token 时不发起请求', async () => {
    window.history.replaceState({}, '', '/verify');
    const fetchMock = vi.fn();
    vi.stubGlobal('fetch', fetchMock);
    render(<VerifyEmailView />);
    expect(await screen.findByRole('heading', { name: '验证失败' })).toBeInTheDocument();
    expect(fetchMock).not.toHaveBeenCalled();
  });
});
