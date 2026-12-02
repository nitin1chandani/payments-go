package wallet

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"strconv"

	"github.com/google/uuid"
	"github.com/nitin1chandani/payments/internal/platform/apperr"
)

// SettlementAccount names the system account that holds funds which get deposited by real users/customers
const SettlementAccount = "settlement"

// MaxAmount caps a single deposit, in minor units: a million dollar or a million euros.
const MaxAmount = 100_000_000

const (
	DefaultPageSize = 20
	MaxPageSize     = 100
)

var ErrWalletNotFound = fmt.Errorf("wallet %w", apperr.ErrNotFound)

type Money struct {
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
}

type EntryPage struct {
	Entries    []Entry
	NextCursor string
}

type Service struct {
	store *Store
}

func NewService(store *Store) *Service {
	return &Service{
		store: store,
	}
}

// currencyCode matchs the shape of an ISO 4217 code, like USD or EUR.
var currencyCode = regexp.MustCompile(`^[A-Z]{3}$`)

func (s *Service) CreateWallet(ctx context.Context, ownerID, currency string) (Account, error) {
	var v apperr.ValidationError
	owner, err := uuid.Parse(ownerID)
	if err != nil || owner == uuid.Nil {
		v.Add("owner_id", "must be a UUID")
	}

	if !currencyCode.MatchString(currency) {
		v.Add("currency", "must be a three-letter ISO 4127 code, like USD")
	}

	if err := v.Err(); err != nil {
		return Account{}, err
	}

	//We support a currency when we have a settlement account to fund it.
	_, err = s.store.GetSystemAccount(ctx, SettlementAccount, currency)
	if errors.Is(err, ErrAccountNotFound) {
		v.Add("currency", "unsupported currency")
		return Account{}, v.Err()
	}

	if err != nil {
		return Account{}, err
	}

	acc, err := s.store.CreateAccount(ctx, NewAccount{
		Kind:          KindWallet,
		OwnerID:       &owner,
		Name:          currency + "wallet",
		Currency:      currency,
		NormalBalance: Credit,
	})

	if errors.Is(err, ErrAccountExists) {
		return Account{}, fmt.Errorf("%w: owner already has a wallet in %s", apperr.ErrConflict, currency)
	}
	return acc, err
}

func (s *Service) GetWalletByID(ctx context.Context, id uuid.UUID) (Account, error) {
	acct, err := s.store.GetAccountByID(ctx, id)

	// system accounts are bank's fund holding accts
	if errors.Is(err, ErrAccountNotFound) || (err == nil && acct.Kind != KindWallet) {
		return Account{}, ErrWalletNotFound
	}
	return acct, err
}

// GetWalletBalance returns wallet's balance
func (s *Service) GetWalletBalance(ctx context.Context, id uuid.UUID) (AccountBalance, error) {
	if _, err := s.GetWalletByID(ctx, id); err != nil {
		return AccountBalance{}, err
	}
	return s.store.GetBalanceByID(ctx, id)
}

func (s *Service) Deposit(ctx context.Context, walletID uuid.UUID, amount Money) (TransactionWithEntries, error) {
	var v apperr.ValidationError
	switch {
	case amount.Amount <= 0:
		v.Add("amount", "must be a positive number of minor units, like 1050 for 10.50")
	case amount.Amount > MaxAmount:
		v.Add("amount", fmt.Sprintf("must be at most %d", MaxAmount))
	}

	w, err := s.GetWalletByID(ctx, walletID)
	if err != nil {
		return TransactionWithEntries{}, err
	}

	if amount.Currency != w.Currency {
		v.Add("currency", "must match the wallet's currency, "+w.Currency)
	}

	if err := v.Err(); err != nil {
		return TransactionWithEntries{}, err
	}

	settlementAccount, err := s.store.GetSystemAccount(ctx, SettlementAccount, amount.Currency)
	if err != nil {
		return TransactionWithEntries{}, fmt.Errorf("settlemtn account for %s: %v", w.Currency, err)
	}

	return s.store.PostTransaction(ctx, NewTransaction{
		Description: "deposit",
		Postings: []Posting{
			{AccountID: settlementAccount.ID, Direction: Debit, Amount: amount.Amount, Currency: w.Currency},
			{AccountID: walletID, Direction: Credit, Amount: amount.Amount, Currency: amount.Currency},
		},
	})
}

func (s *Service) GetEntries(ctx context.Context, walletID uuid.UUID, cursor string, limit int) (EntryPage, error) {
	var v apperr.ValidationError
	if limit < 1 || limit > MaxPageSize {
		v.Add("limit", fmt.Sprintf("must be between 1 and %d", MaxPageSize))
	}

	before, err := decodeCursor(cursor)
	if err != nil {
		v.Add("cursor", "invalid cursor")
	}

	if err := v.Err(); err != nil {
		return EntryPage{}, err
	}

	if _, err := s.GetWalletByID(ctx, walletID); err != nil {
		return EntryPage{}, err
	}

	entries, err := s.store.ListEntriesByAccountID(ctx, walletID, before, int32(limit+1))
	if err != nil {
		return EntryPage{}, err
	}
	page := EntryPage{
		Entries: entries,
	}

	if len(entries) > limit {
		page.Entries = entries[:limit]
		page.NextCursor = encodeCursor(entries[limit-1].ID)
	}
	return page, nil
}

func encodeCursor(id int64) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(id, 10)))
}

func decodeCursor(cursor string) (int64, error) {
	if cursor == "" {
		return 0, nil
	}

	b, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return 0, err
	}
	return strconv.ParseInt(string(b), 10, 64)
}
