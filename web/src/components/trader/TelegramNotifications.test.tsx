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
it('shows managed credentials and saves the notification toggle',async()=>{
 render(<TelegramNotifications />)
 const manage=screen.getByRole('button',{name:'Manage Telegram connection'})
 await waitFor(()=>expect(manage).toBeEnabled())
 fireEvent.click(manage)
 const toggle=screen.getByRole('button',{name:'Toggle Telegram notifications'})
 await waitFor(()=>expect(toggle).toBeEnabled())
 expect(screen.getByLabelText('Bot token')).toBeDisabled()
 expect(screen.getByLabelText('Chat ID')).toBeDisabled()
 expect(screen.queryByRole('checkbox')).toBeNull()
 fireEvent.click(toggle)
 await waitFor(()=>expect(mocks.put).toHaveBeenCalledWith('/api/telegram-notifications',expect.objectContaining({enabled:true,botToken:'',chatId:'123'})))
 expect(toggle).toHaveAttribute('aria-pressed','true')
 expect(await screen.findByRole('status')).toHaveTextContent('Telegram settings saved.')
})
it('sends a test only when explicitly clicked',async()=>{
 render(<TelegramNotifications />)
 const manage=screen.getByRole('button',{name:'Manage Telegram connection'})
 await waitFor(()=>expect(manage).toBeEnabled())
 fireEvent.click(manage)
 const button=screen.getByRole('button',{name:'Send test message'})
 await waitFor(()=>expect(button).toBeEnabled())
 expect(mocks.post).not.toHaveBeenCalled()
 fireEvent.click(button)
 await waitFor(()=>expect(mocks.post).toHaveBeenCalledWith('/api/telegram-notifications/test',{}))
})

it('keeps the previous state when toggling fails',async()=>{
 mocks.put.mockResolvedValueOnce({success:false,message:'Invalid credentials'})
 render(<TelegramNotifications />)
 const manage=screen.getByRole('button',{name:'Manage Telegram connection'})
 await waitFor(()=>expect(manage).toBeEnabled())
 fireEvent.click(manage)
 const toggle=screen.getByRole('button',{name:'Toggle Telegram notifications'})
 await waitFor(()=>expect(toggle).toBeEnabled())
 fireEvent.click(toggle)
 expect(await screen.findByRole('status')).toHaveTextContent('Invalid credentials')
 expect(toggle).toHaveAttribute('aria-pressed','false')
})

it('opens and closes the connection dialog without saving',async()=>{
 render(<TelegramNotifications />)
 const manage=screen.getByRole('button',{name:'Manage Telegram connection'})
 await waitFor(()=>expect(manage).toBeEnabled())
 expect(manage).toHaveTextContent('Disabled')
 expect(screen.queryByRole('dialog')).toBeNull()
 fireEvent.click(manage)
 expect(screen.getByRole('dialog',{name:'Telegram connection'})).toBeInTheDocument()
 fireEvent.keyDown(document,{key:'Escape'})
 expect(screen.queryByRole('dialog')).toBeNull()
 expect(manage).toHaveFocus()
 expect(mocks.put).not.toHaveBeenCalled()
})
