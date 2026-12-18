package password

import (
	"errors"
	"golang.org/x/crypto/bcrypt"
)

// Missing users use a dummy hash with bcrypt.DefaultCost (10).
const dummyHash = "$2a$10$0ViizhPzqLFp6.tDCmLbuenHX2cJ26m0i5t6D4OUVi6vTv1l2Lv.y"

type Hasher struct{}

func (Hasher) Hash(plain string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(plain), bcrypt.DefaultCost)
	return string(hash), err
}
func (Hasher) Compare(hash, plain string) (bool, error) {
	err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(plain))
	if errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
		return false, nil
	}
	return err == nil, err
}
func (h Hasher) CompareUnknown(plain string) error {
	_, err := h.Compare(dummyHash, plain)
	return err
}
