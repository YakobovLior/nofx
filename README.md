# NOFX · Bybit Demo Autopilot

This fork runs Bybit Demo Trading for USDT perpetuals. Live exchanges, Bybit testnet and Frontier execution are disabled. Use a fresh data directory and **only Demo Trading keys**. AI provider calls can cost real money.

## Run locally

Use this fork's source build. Upstream installers and prebuilt images support real orders and must never be used for this demo.

1. In a fresh clone, create a private local .env file with the following commands. Keep the generated keys for subsequent runs.
2. Start Docker and run the source build.

~~~sh
umask 077
if [ ! -e .env ]; then
  {
    echo NOFX_BIND_ADDRESS=127.0.0.1
    echo NOFX_BACKEND_PORT=18080
    echo NOFX_FRONTEND_PORT=3000
    echo JWT_SECRET=$(openssl rand -base64 32)
    echo DATA_ENCRYPTION_KEY=$(openssl rand -base64 32)
    printf 'RSA_PRIVATE_KEY='
    openssl genrsa 2048 | awk '{printf "%s\\n", $0}'
    echo
  } > .env
fi
docker compose up -d --build
docker compose logs nofx | grep 'Setup token'
~~~

3. Open [local registration](http://127.0.0.1:3000/register). Use the private setup token once to create the owner. In Config → Connections, add your AI model and a Bybit **Demo Trading** Unified account in one-way mode. Generate the key inside Bybit Demo Trading with derivatives read and trade permissions. Never enter live keys.
4. Check that the balance matches the virtual balance before creating a strategy with USDT perpetual symbols. In Config → Autopilot, create a trader with that strategy and start it when ready. Verify fills, positions and stops in [Bybit Demo Trading](https://bybit-exchange.github.io/docs/v5/demo). Stopping the app does not close open demo positions.
5. Run `go test ./trader/bybit ./trader ./api -run TestDemoOnly` for offline routing tests.

## Upstream reference

The following sections describe the original project. Live exchange capabilities, installer instructions, and Frontier charts below do not apply to this fork.

## Frontier

A chart, a conversation and a trade you can inspect before placing it.

1. **Choose a market.** Browse top-volume instruments, search native exchange symbols or use the Binance AI500 list. Stock-linked markets appear where supported by the venue.
2. **Compare ways to enter.** Request market, limit, weighted ladder and TWAP plans. See entry prices, stop loss, targets, leverage, position value and estimated margin together.
3. **Review and trade.** Select a plan to focus the chart. Review the current account and order details, then explicitly approve execution.
4. **Manage the position.** Check live positions and exchange orders below the chart, with controls for manual entries and closing positions.

Frontier supports **Binance USDT perpetuals, Hyperliquid, OKX and Bitget**. You can browse public markets before connecting an execution account; trading requires a matching account. Generating a plan does not submit an order.

| Entry | How it works |
| :---- | :----------- |
| **Market** | Enter at the available market price after approval; the displayed entry is an estimate. |
| **Limit** | Submit an entry at a chosen price. |
| **Ladder** | Split the position across weighted price levels. |
| **TWAP** | Release a finite sequence of orders over time, within the approved price limits. |

Limit orders and scheduled slices may remain unfilled. [Execution details and recovery](docs/features/trade-planning.md).

## Autopilot

For strategies you want to run continuously, configure a trader with a model, exchange account and strategy. Autopilot reads the market, makes decisions and routes orders through the NOFX exchange runtime. The Dashboard shows positions, performance and decision history.

**Frontier requires approval for each trade. Autopilot can place trades while it is running.** Starting or stopping Autopilot is a separate action.

| Workspace | What you do there |
| :-------- | :---------------- |
| **Config** | Connect models, fund the AI wallet and manage trading accounts. |
| **Frontier** | Explore markets, compare entry plans and place reviewed orders. |
| **Dashboard** | Follow your running traders, positions and decision history. |
| **Strategy** | Configure market selection, indicators, sizing and trading instructions. |
| **Leaderboard** | Compare published trader performance. |

## Your first session

1. **Create your local account.** Sign in to the instance you just started.
2. **Set up AI in Config.** Choose a model. With Claw402, create or import an AI fee wallet, save its private key and fund its address with **USDC on Base**. This balance pays for model and paid-data requests.
3. **Add a trading account.** Connect the exchange you want to use. Check its account equity and available balance. Trading funds stay separate from your AI fee wallet.
4. **Open Frontier.** Select the exchange, account and market. Generate plans, compare them on the chart and review an order when you are ready.

For continuous trading, configure and start Autopilot separately.

### Updating an installer-based installation

After stopping active Autopilot traders and reviewing any running Frontier execution, run these commands from your installation directory (by default `~/nofx`):

```bash
docker compose pull
docker compose up -d
```

Keep `.env` and the `data/` directory when upgrading; they contain configuration, encryption material and saved application state.

After restarting, check positions and orders at the exchange and reconcile any execution marked as needing attention before placing another trade. Stopping a process does not close its positions.

## Source builds and other options

<details>
<summary>Developers: build and update from source</summary>

Use this option when developing NOFX or testing source changes before published images are updated. Install Git and Docker with Compose, and start Docker:

```bash
git clone --recurse-submodules https://github.com/NoFxAiOS/nofx.git
cd nofx
./start.sh start --build
```

The startup script creates `.env` when needed and generates missing encryption keys. If you cloned without submodules, run `git submodule update --init web/vendor/charting` before building. TradingView chart assets are subject to their applicable license; see [chart integration notes](docs/features/trade-planning.md#harness-chart-and-plugins).

To update a source installation, stop active Autopilot traders and review running Frontier execution, then:

```bash
git pull --ff-only
git submodule update --init web/vendor/charting
./start.sh start --build
```

</details>

<details>
<summary>Windows, Railway and remote deployments</summary>

**Windows**

Use Docker Desktop and a Bash environment such as WSL2, then run the one-line installer above.

**Railway**

[![Deploy on Railway](https://railway.com/button.svg)](https://railway.com/deploy/nofx?referralCode=nofx)

**Remote deployments**

All Compose configurations (source, production and stable) bind the frontend and API to `127.0.0.1` by default. For remote access, use an SSH tunnel (`ssh -N -L 3000:127.0.0.1:3000 user@your-server`, then open `http://127.0.0.1:3000`) or an authenticated HTTPS reverse proxy. For HTTPS with automatic certificates, add the `docker-compose.https.yml` overlay (see [Remote access, HTTPS and first-run setup](docs/getting-started/https.md)). Creating the first (owner) account requires the setup token printed in the server log (`docker compose logs nofx | grep "Setup token"`) or the `NOFX_SETUP_TOKEN` you configured, so an instance cannot be claimed just by reaching it.

The native Go server also defaults to `127.0.0.1` (`NOFX_API_BIND_ADDRESS`). Docker explicitly listens on its internal interface so the frontend proxy can reach it; `NOFX_BIND_ADDRESS` controls the host-published ports independently.

**Upgrade notice:** previously published ports may become loopback-only when containers are recreated with the new Compose configuration. Set up your tunnel/HTTPS proxy first; do not restore public plaintext HTTP just to make the old URL work. `NOFX_BIND_ADDRESS` is an explicit override for secured network deployments. TLS must cover browser-to-proxy traffic; application field encryption (`TRANSPORT_ENCRYPTION`) does not protect login passwords or bearer tokens and is not a substitute for HTTPS.

Forwarded client IP headers are ignored by default. If using a reverse proxy, set `NOFX_TRUSTED_PROXIES` to its exact IPs/CIDRs only, and have the proxy overwrite or correctly append the real connecting client address. Never trust `0.0.0.0/0`, `::/0`, or a network that contains untrusted clients. Without this setting, users behind the proxy share the login throttle; authentication still works. Password changes (including CLI resets) invalidate existing sessions; sign in again afterward. Logout revocations are stored in the database and survive restarts.

This security upgrade requires a fresh web login once: old tokens without unique session IDs are rejected, preventing old in-memory logout records from being lost and sessions revived on restart. Accounts, passwords and trading records are preserved.

</details>

<details>
<summary>Development without Docker</summary>

Use the Go version specified in [go.mod](go.mod), Node.js 24 as used by the frontend Docker build, and TA-Lib. Initialize the charting submodule before starting the frontend. Configure the environment using [.env.example](.env.example).

```bash
# Backend
go build -o nofx .
./nofx

# Frontend, in a second terminal
cd web
npm ci
npm run dev
```

</details>

## Models and data

Frontier and Autopilot reuse models configured in NOFX. [Claw402](https://claw402.ai) provides access to multiple models with usage settled in USDC on Base; choose the model in Config and switch it in the workspace.

Exchange prices and candles come from the selected venue. AI500 and supported holder analytics use paid Claw402 routes. Data availability depends on the market and provider: a Hyperliquid holder dataset is not a substitute for Binance, OKX or Bitget data. The activity stream shows data reads and planning progress.

AI fees, paid-data fees and exchange trading funds are separate. Model requests can incur charges even when no trade is placed.

## Exchanges

Frontier currently exposes Binance, Hyperliquid, OKX and Bitget. The broader NOFX runtime also includes Bybit, Gate, KuCoin, Aster and Lighter. Available products, order types and account permissions depend on the exchange.

The links below are partner registration links that support development. Fee offers are set by each exchange.

| Exchange                                                                                                                      | Status | Partner link                                                          |
| :---------------------------------------------------------------------------------------------------------------------------- | :----: | :---------------------------------------------------------------------------------- |
| <img src="web/public/exchange-icons/binance.jpg" width="20" height="20" style="vertical-align: middle;"/> **Binance**       |   ✅   | [Register](https://www.binance.com/join?ref=NOFXENG)                                |
| <img src="web/public/exchange-icons/bybit.png" width="20" height="20" style="vertical-align: middle;"/> **Bybit**           |   ✅   | [Register](https://partner.bybit.com/b/83856)                                       |
| <img src="web/public/exchange-icons/okx.svg" width="20" height="20" style="vertical-align: middle;"/> **OKX**               |   ✅   | [Register](https://www.okx.com/join/1865360)                                        |
| <img src="web/public/exchange-icons/hyperliquid.png" width="20" height="20" style="vertical-align: middle;"/> **Hyperliquid** |   ✅   | [Register](https://app.hyperliquid.xyz/join/AITRADING)                              |
| <img src="web/public/exchange-icons/bitget.svg" width="20" height="20" style="vertical-align: middle;"/> **Bitget**         |   ✅   | [Register](https://www.bitget.com/referral/register?from=referral&clacCode=c8a43172) |
| <img src="web/public/exchange-icons/kucoin.svg" width="20" height="20" style="vertical-align: middle;"/> **KuCoin**         |   ✅   | [Register](https://www.kucoin.com/r/broker/CXEV7XKK)                                |
| <img src="web/public/exchange-icons/gate.svg" width="20" height="20" style="vertical-align: middle;"/> **Gate**             |   ✅   | [Register](https://www.gatenode.xyz/share/VQBGUAxY)                                 |
| <img src="web/public/exchange-icons/aster.svg" width="20" height="20" style="vertical-align: middle;"/> **Aster**           |   ✅   | [Register](https://www.asterdex.com/en/referral/fdfc0e)                             |
| <img src="web/public/exchange-icons/lighter.png" width="20" height="20" style="vertical-align: middle;"/> **Lighter**       |   ✅   | [Register](https://app.lighter.xyz/?referral=68151432)                              |

## How execution works

Plans and strategy decisions use the existing NOFX exchange adapters. The model does not receive wallet private keys or exchange credentials in its prompt.

- **Reviewable orders.** Frontier shows account, sizing, entry and exit details before approval. Autopilot follows its configured strategy and runtime limits.
- **Account-aware sizing.** Frontier uses the selected leverage and current available margin, with execution costs reserved. Quantity, tick size and venue limits still apply.
- **Exchange-side exits.** The runtime places supported stop-loss and take-profit orders as fills are observed. Entry and protection are not atomic; inspect the exchange if protection fails.
- **Order reconciliation.** Uncertain submission results are checked against the exchange rather than blindly resubmitted. Unresolved executions can pause further entries.
- **Local configuration.** Exchange credentials are stored encrypted by the NOFX server. Your installation also holds signing material, so protect its files and backups.

## Architecture

```text
Desktop browser
  Frontier · Config · Dashboard · Strategy
                    │
                NOFX API
                    │
       ┌────────────┴────────────┐
  Frontier planning         Autopilot
  Review and approval       Strategy loop
       └────────────┬────────────┘
              Shared execution
              Exchange adapters
                    │
             Your trading accounts

Models and paid data: NOFX provider clients · Claw402
Storage: local configuration, plans and execution records
```

<details>
<summary>Earlier interface walkthrough</summary>

This video shows an earlier version of the interface. Navigation and visual design have since changed.

https://github.com/user-attachments/assets/3310f495-14c5-4586-a1cc-3d32e44aa505

</details>

## Brand assets

- [Logo mark — SVG](web/public/icons/nofx-flow.svg)
- [GitHub avatar — PNG, 512 × 512](web/public/brand/nofx-avatar-512.png)
- [GitHub avatar — SVG source](web/public/brand/nofx-avatar.svg)
- [README banner — SVG](docs/assets/nofx-banner.svg)

## Documentation

| Guide | Contents |
| :---- | :------- |
| [Frontier](docs/features/trade-planning.md) | Planning, live execution, data and recovery |
| [Getting started](docs/getting-started/README.md) | Deployment and exchange API guides |
| [Architecture](docs/architecture/README.md) | System design and module index |
| [Strategy module](docs/architecture/STRATEGY_MODULE.md) | Coin selection, AI prompts and execution |
| [FAQ](docs/guides/faq.en.md) | Common questions |
| [Troubleshooting](docs/guides/TROUBLESHOOTING.md) | Diagnosing common issues |

## Community


[Telegram](https://t.me/nofx_dev_community) · [Twitter/X](https://x.com/vergex_ai) · [Issues](https://github.com/NoFxAiOS/nofx/issues) · [vergex.trade](https://vergex.trade) · [Live dashboard](https://vergex.trade/explore)

## Contributing

Code, documentation, translations, and bug reports are all welcome — see the [Contributing Guide](CONTRIBUTING.md), [Code of Conduct](CODE_OF_CONDUCT.md), and [Security Policy](SECURITY.md).

NOFX tracks meaningful contributions and intends to reward contributors as the ecosystem grows. Priority issues carry higher weight.

| Contribution      | Weight |
| :---------------- | :----: |
| Pinned Issue PRs  | ★★★★★★ |
| Code (Merged PRs) | ★★★★★  |
| Bug Fixes         |  ★★★★  |
| Feature Ideas     |  ★★★   |
| Bug Reports       |   ★★   |
| Documentation     |   ★★   |

<a href="https://github.com/NoFxAiOS/nofx/graphs/contributors">
  <img src="https://contrib.rocks/image?repo=NoFxAiOS/nofx" alt="Contributors"/>
</a>

## Sponsors

<a href="https://github.com/pjl914335852-ux"><img src="https://github.com/pjl914335852-ux.png" width="50" height="50" style="border-radius:50%"/></a>
<a href="https://github.com/cat9999aaa"><img src="https://github.com/cat9999aaa.png" width="50" height="50" style="border-radius:50%"/></a>
<a href="https://github.com/1733055465"><img src="https://github.com/1733055465.png" width="50" height="50" style="border-radius:50%"/></a>
<a href="https://github.com/kolal2020"><img src="https://github.com/kolal2020.png" width="50" height="50" style="border-radius:50%"/></a>
<a href="https://github.com/CyberFFarm"><img src="https://github.com/CyberFFarm.png" width="50" height="50" style="border-radius:50%"/></a>
<a href="https://github.com/vip3001003"><img src="https://github.com/vip3001003.png" width="50" height="50" style="border-radius:50%"/></a>
<a href="https://github.com/mrtluh"><img src="https://github.com/mrtluh.png" width="50" height="50" style="border-radius:50%"/></a>
<a href="https://github.com/cpcp1117-source"><img src="https://github.com/cpcp1117-source.png" width="50" height="50" style="border-radius:50%"/></a>
<a href="https://github.com/match-007"><img src="https://github.com/match-007.png" width="50" height="50" style="border-radius:50%"/></a>
<a href="https://github.com/leiwuhen1715"><img src="https://github.com/leiwuhen1715.png" width="50" height="50" style="border-radius:50%"/></a>
<a href="https://github.com/SHAOXIA1991"><img src="https://github.com/SHAOXIA1991.png" width="50" height="50" style="border-radius:50%"/></a>

[Become a sponsor](https://github.com/sponsors/NoFxAiOS)

<br/>

If NOFX is useful to you, a star helps other traders find it.

[![Star History Chart](https://star-history.dera.page/svg?repos=NoFxAiOS/nofx&type=Date)](https://star-history.dera.page/#NoFxAiOS/nofx&Date)

## License

[AGPL-3.0](LICENSE)

<sub>Automated trading involves substantial risk. AI-driven strategies are experimental and can lose money. Size positions appropriately, understand each venue, and never trade funds you cannot afford to lose. Full [disclaimer](DISCLAIMER.md).</sub>

### Telegram notifications

Open **Config → Connections → Telegram notifications**. Enter the bot token and
chat ID used by AITrader, or configure `NOFX_TELEGRAM_BOT_TOKEN` and
`NOFX_TELEGRAM_CHAT_ID` in the backend environment. The AITrader variable names
`VITE_TELEGRAM_BOT_TOKEN` and `VITE_TELEGRAM_CHAT_ID` are also accepted.
Environment-managed fields are read-only. Save settings, then use **Send test
message** to verify delivery. Enable notifications when ready.

Messages have a `[NOFX]` prefix. The backend polls Bybit Demo execution
history for confirmed Autonomous AI Sniper fills, including stop and target
closes. Each partial fill can produce an alert. Shared-account positions whose
ownership cannot be established are skipped. The initial history lookup covers
up to seven days, so older positions may lack an ownership record. Alerts
continue when Autopilot is stopped while the backend remains online. Delivery
failures are retried while notifications are enabled. **Order failed or blocked**
alerts cover rejected Sniper order attempts and local checks such as insufficient
available margin. HOLD and WAIT decisions remain silent. For uncertain network
failures, check Bybit Demo for the actual order status. Telegram receives trade
symbols, direction, estimated initial margin, AI reason and model for opens, and
close trigger and available realized P&L for closes. Open alerts include the
submitted TP and SL prices and directional percentage distances from the
fill price when recorded. Older orders without saved protection levels show
unavailable. Margin is the filled entry
notional divided by leverage, allocated to the filled or closed quantity. It
excludes fees and may differ from exchange margin figures. Unknown triggers or
missing historical context are shown as unavailable.


### Sniper position sizing on Bybit Demo

Set **AI Sniper → Autopilot → Risk per position** and save to change the
percentage for new entries. The default is 10%. For each new entry, NOFX
calculates quantity using the configured percentage of the latest Bybit
wallet balance divided by the absolute difference between the current price
and the tick-rounded stop price. Notional is quantity times price. Gemini
selects the stop, target and leverage. Quantity is rounded down to the contract
step and capped by contract limits and 90% of available margin at the selected
leverage. Orders below exchange minimums are rejected.

For example, a 600 USDT wallet and a 1.5% stop distance imply a 60 USDT
planned loss and 4,000 USDT notional before rounding and caps. At 20x the
initial margin is approximately 200 USDT. Each subsequent entry uses the
latest wallet balance. Existing positions are unchanged. Fees, funding,
slippage, gaps and liquidation can increase actual losses. Multiple open
positions can expose the account to more than 10% combined planned loss.
