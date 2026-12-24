import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, expect, it, vi } from 'vitest'
import { SniperPage } from './SniperPage'

vi.mock('./StrategyStudioPage', () => ({ StrategyStudioPage: () => null }))
vi.mock('../lib/api/helpers', () => ({
  getAuthHeaders: () => ({}),
  handleJSONResponse: (response: Response) => response.json(),
}))

afterEach(() => vi.unstubAllGlobals())

it('saves the chosen risk percentage with the current settings', async () => {
  const initial = { symbols: ['ETHUSDT'], running: true, created: true, interval: 5, riskPercent: 10 }
  const fetchMock = vi.fn()
    .mockResolvedValueOnce({ json: async () => initial })
    .mockResolvedValueOnce({ json: async () => ({ ...initial, riskPercent: 5 }) })
  vi.stubGlobal('fetch', fetchMock)
  render(<MemoryRouter><SniperPage /></MemoryRouter>)
  const risk = screen.getByLabelText('Risk per position')
  await waitFor(() => expect(risk).toBeEnabled())
  expect(risk).toHaveValue(10)
  fireEvent.change(risk, { target: { value: '5' } })
  fireEvent.click(screen.getByRole('button', { name: 'Save settings' }))
  await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(2))
  expect(JSON.parse(fetchMock.mock.calls[1][1].body)).toMatchObject({
    riskPercent: 5, previousRiskPercent: 10, interval: 5, symbols: ['ETHUSDT'],
  })
})

it('blocks invalid risk settings', async () => {
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
    json: async () => ({ symbols: [], running: false, created: true, interval: 5, riskPercent: 10 }),
  }))
  render(<MemoryRouter><SniperPage /></MemoryRouter>)
  const risk = screen.getByLabelText('Risk per position')
  await waitFor(() => expect(risk).toBeEnabled())
  fireEvent.change(risk, { target: { value: '0' } })
  expect(screen.getByRole('button', { name: 'Save settings' })).toBeDisabled()
})
