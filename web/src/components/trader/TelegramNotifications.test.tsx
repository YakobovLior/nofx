import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import { beforeEach, expect, it, vi } from 'vitest'
import { TelegramNotifications } from './TelegramNotifications'

const mocks=vi.hoisted(()=>({
 get:vi.fn(),put:vi.fn(),post:vi.fn(),crypto:vi.fn(),
}))
vi.mock('../../lib/api/helpers',()=>({
 API_BASE:'/api',
 httpClient:{get:mocks.get,put:mocks.put,post:mocks.post},
 CryptoService:{fetchCryptoConfig:mocks.crypto},
}))
const config={hasBotToken:true,chatId:'123',enabled:false,notifyOpened:true,notifyClosed:true,notifyRejected:true,tokenFromEnv:true,chatFromEnv:true}
beforeEach(()=>{
 vi.clearAllMocks()
 mocks.get.mockResolvedValue({success:true,data:config})
 mocks.put.mockResolvedValue({success:true,data:{...config,enabled:true}})
 mocks.post.mockResolvedValue({success:true,data:{ok:true}})
 mocks.crypto.mockResolvedValue({transport_encryption:false})
})
it('shows managed credentials without exposing the token and saves preferences',async()=>{
 render(<TelegramNotifications />)
 await waitFor(()=>expect(screen.getByLabelText('Enable notifications')).toBeEnabled())
 expect(screen.getByLabelText('Bot token')).toBeDisabled()
 expect(screen.getByLabelText('Chat ID')).toBeDisabled()
 fireEvent.click(screen.getByLabelText('Enable notifications'))
 fireEvent.click(screen.getByRole('button',{name:'Save settings'}))
 await waitFor(()=>expect(mocks.put).toHaveBeenCalledWith('/api/telegram-notifications',expect.objectContaining({enabled:true,botToken:'',chatId:'123'})))
 expect(await screen.findByRole('status')).toHaveTextContent('Telegram settings saved.')
})
it('sends a test only when explicitly clicked',async()=>{
 render(<TelegramNotifications />)
 const button=screen.getByRole('button',{name:'Send test message'})
 await waitFor(()=>expect(button).toBeEnabled())
 expect(mocks.post).not.toHaveBeenCalled()
 fireEvent.click(button)
 await waitFor(()=>expect(mocks.post).toHaveBeenCalledWith('/api/telegram-notifications/test',{}))
})

it('saves the order failure preference',async()=>{
 render(<TelegramNotifications />)
 const box=screen.getByLabelText('Order failed or blocked')
 await waitFor(()=>expect(box).toBeEnabled())
 expect(box).toBeChecked()
 fireEvent.click(box)
 fireEvent.click(screen.getByRole('button',{name:'Save settings'}))
 await waitFor(()=>expect(mocks.put).toHaveBeenCalledWith('/api/telegram-notifications',expect.objectContaining({notifyRejected:false})))
})
