package httpapi

import (
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson/primitive"

	"github.com/pulsepoll/backend/internal/auth"
	"github.com/pulsepoll/backend/internal/models"
	"github.com/pulsepoll/backend/internal/store"
	"github.com/pulsepoll/backend/internal/validate"
)

type userDTO struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

func toUserDTO(u *models.User) userDTO {
	return userDTO{ID: u.ID.Hex(), Name: u.Name, Email: u.Email}
}

func (a *API) signup(c *gin.Context) {
	var req struct {
		Name     string `json:"name"`
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		badJSON(c)
		return
	}
	in := validate.Signup{Name: req.Name, Email: req.Email, Password: req.Password}
	if errs := in.Validate(); len(errs) > 0 {
		failFields(c, errs)
		return
	}

	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		internal(c, err)
		return
	}
	u := &models.User{Name: in.Name, Email: in.Email, PasswordHash: hash, CreatedAt: time.Now().UTC()}
	if err := a.store.CreateUser(c.Request.Context(), u); err != nil {
		if errors.Is(err, store.ErrEmailTaken) {
			failFields(c, validate.Errors{"email": "An account with this email already exists"})
			return
		}
		internal(c, err)
		return
	}
	if !a.startSession(c, u) {
		return
	}
	c.JSON(http.StatusCreated, gin.H{"user": toUserDTO(u)})
}

func (a *API) login(c *gin.Context) {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		badJSON(c)
		return
	}
	in := validate.Login{Email: req.Email, Password: req.Password}
	if errs := in.Validate(); len(errs) > 0 {
		failFields(c, errs)
		return
	}

	u, err := a.store.UserByEmail(c.Request.Context(), in.Email)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		internal(c, err)
		return
	}
	hash := ""
	if u != nil {
		hash = u.PasswordHash
	}
	// Same message and same bcrypt cost whether the email exists or not.
	if !auth.CheckPassword(hash, in.Password) {
		fail(c, http.StatusUnauthorized, "Incorrect email or password")
		return
	}
	if !a.startSession(c, u) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"user": toUserDTO(u)})
}

func (a *API) logout(c *gin.Context) {
	a.setSessionCookie(c, "", -1)
	c.Status(http.StatusNoContent)
}

func (a *API) me(c *gin.Context) {
	cl := claimsFrom(c)
	id, err := primitive.ObjectIDFromHex(cl.Subject)
	if err != nil {
		fail(c, http.StatusUnauthorized, "Please log in to continue")
		return
	}
	u, err := a.store.UserByID(c.Request.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		a.setSessionCookie(c, "", -1)
		fail(c, http.StatusUnauthorized, "Please log in to continue")
		return
	}
	if err != nil {
		internal(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"user": toUserDTO(u)})
}

func (a *API) startSession(c *gin.Context, u *models.User) bool {
	tok, err := a.tokens.Issue(u.ID.Hex(), u.Name)
	if err != nil {
		internal(c, err)
		return false
	}
	a.setSessionCookie(c, tok, int(a.tokens.TTL.Seconds()))
	return true
}

// The session lives in an HttpOnly cookie, so page scripts (and any XSS)
// can never read the token.
func (a *API) setSessionCookie(c *gin.Context, value string, maxAge int) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name: sessionCookie, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: a.cfg.CookieSecure, SameSite: http.SameSiteLaxMode,
	})
}
