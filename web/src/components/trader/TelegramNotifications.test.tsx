import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import { beforeEach, expect, it, vi } from 'vitest'
import { TelegramNotifications } from './TelegramNotifications'

const mocks = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn(), post: vi.fn(), crypto: vi.fn() }))
vi.mock('../../lib/api/helpers', () => ({
  API_BASE: '/api',
  httpClient: { get: mocks.get, put: mocks.put, post: mocks.post },
  CryptoService: { fetchCryptoConfig: mocks.crypto },
}))
const config = { hasBotToken: true, chatId: '123', enabled: true, tokenFromEnv: true, chatFromEnv: false }
beforeEach(() => {
  vi.clearAllMocks()
  mocks.get.mockResolvedValue({ success: true, data: config })
  mocks.put.mockImplementation(async (_url, data) => ({ success: true, data: { ...config, ...data } }))
  mocks.post.mockResolvedValue({ success: true })
  mocks.crypto.mockResolvedValue({ transport_encryption: false })
})
async function openDialog() {
  render(<TelegramNotifications />)
  const manage = screen.getByRole('button', { name: 'Manage Telegram connection' })
  await waitFor(() => expect(manage).toBeEnabled())
  fireEvent.click(manage)
  return manage
}
it('disables notifications when the saved chat ID is cleared', async () => {
  const manage = await openDialog()
  expect(screen.queryByRole('button', { name: 'Toggle Telegram notifications' })).toBeNull()
  fireEvent.change(screen.getByLabelText('Chat ID'), { target: { value: '  ' } })
  fireEvent.click(screen.getByRole('button', { name: 'Save settings' }))
  await waitFor(() => expect(mocks.put).toHaveBeenCalledWith('/api/telegram-notifications', { botToken: '', chatId: '', enabled: false }))
  await waitFor(() => expect(manage).toHaveTextContent('Disabled'))
})
it('enables notifications when a chat ID is saved', async () => {
  mocks.get.mockResolvedValue({ success: true, data: { ...config, chatId: '', enabled: false } })
  const manage = await openDialog()
  fireEvent.change(screen.getByLabelText('Chat ID'), { target: { value: '456' } })
  fireEvent.click(screen.getByRole('button', { name: 'Save settings' }))
  await waitFor(() => expect(manage).toHaveTextContent('Enabled'))
})
it('sends a test only when explicitly clicked', async () => {
  await openDialog()
  expect(mocks.post).not.toHaveBeenCalled()
  fireEvent.click(screen.getByRole('button', { name: 'Send test message' }))
  await waitFor(() => expect(mocks.post).toHaveBeenCalledWith('/api/telegram-notifications/test', {}))
})
it('keeps the saved status when saving fails', async () => {
  mocks.put.mockResolvedValueOnce({ success: false, message: 'Invalid credentials' })
  const manage = await openDialog()
  fireEvent.change(screen.getByLabelText('Chat ID'), { target: { value: '' } })
  fireEvent.click(screen.getByRole('button', { name: 'Save settings' }))
  expect(await screen.findByRole('status')).toHaveTextContent('Invalid credentials')
  expect(manage).toHaveTextContent('Enabled')
})
it('closes without saving', async () => {
  const manage = await openDialog()
  fireEvent.keyDown(document, { key: 'Escape' })
  expect(screen.queryByRole('dialog')).toBeNull()
  expect(manage).toHaveFocus()
  expect(mocks.put).not.toHaveBeenCalled()
})
