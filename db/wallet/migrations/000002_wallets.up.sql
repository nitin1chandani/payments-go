BEGIN;

-- account_kind tells account belongs to system or a customer
-- wallet - is a regular customer account
-- system - bank/app's account to hold money
CREATE TYPE account_kind AS ENUM ('wallet', 'system');

-- Add kind column - type account_kind
ALTER TABLE accounts ADD COLUMN kind account_kind NOT NULL DEFAULT 'wallet';

-- Update accounts with kind system whose ownere id null
UPDATE accounts SET kind = 'system' WHERE owner_id IS NULL;

-- dropping default 
ALTER TABLE accounts ALTER COLUMN kind DROP DEFAULT;

-- Constraint for wallet account, as it should have owner always and system should not
ALTER TABLE accounts ADD CONSTRAINT account_kind_owner_check
    CHECK ((kind='wallet') = (owner_id IS NOT NULL));


-- enforcing user is to currency uniqueness for wallet account
CREATE UNIQUE INDEX accounts_wallet_owner_currency_idx
    ON accounts (owner_id, currency) WHERE kind = 'wallet';

-- enforcing name is to currency uniqueness for system account
CREATE UNIQUE INDEX accounts_wallet_system_currency_idx
    ON accounts (name, currency) WHERE kind = 'system';

-- Deposits are funded into settlement account: the money we hold at our bank.
-- One per supported currency; a new currency is a new migration.
INSERT INTO accounts (kind, name, currency, normal_balance) VALUES
    ('system', 'settlement', 'EUR', 'debit'),
    ('system', 'settlement', 'GBP', 'debit'),
    ('system', 'settlement', 'JPY', 'debit'),
    ('system', 'settlement', 'USD', 'debit'),
    ('system', 'settlement', 'INR', 'debit')
ON CONFLICT (name, currency) WHERE kind = 'system' DO NOTHING;


-- Listing a wallet's entries read them in id order. This index serves
-- that directly, and replace the index on account_id alone.
CREATE INDEX entries_account_id_id_idx ON entries(account_id, id);
DROP INDEX entries_account_id_idx;

COMMIT;