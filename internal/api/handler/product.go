package handler

import (
	"net/http"

	"kart-challenge/internal/api/response"
	"kart-challenge/internal/domain/entity"

	"github.com/gin-gonic/gin"
)

const (
	ErrProductInvalidInput = "Invalid input"
	ErrProductNotFound     = "Product not found"
	ErrProductCreate       = "Failed to create product"
)

func (h *Handler) ListProducts() gin.HandlerFunc {
	return func(c *gin.Context) {
		var products []entity.Product
		h.DB.Find(&products)
		c.JSON(http.StatusOK, products)
	}
}

func (h *Handler) GetProduct() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("productId")
		var product entity.Product
		if err := h.DB.First(&product, "id = ?", id).Error; err != nil {
			response.RespondError(c, http.StatusNotFound, ErrProductNotFound, err)
			return
		}
		c.JSON(http.StatusOK, product)
	}
}

func (h *Handler) CreateProduct() gin.HandlerFunc {
	return func(c *gin.Context) {
		var product entity.Product
		if err := c.ShouldBindJSON(&product); err != nil {
			response.RespondError(c, http.StatusBadRequest, ErrProductInvalidInput, err)
			return
		}

		if err := h.DB.Create(&product).Error; err != nil {
			response.RespondError(c, http.StatusInternalServerError, ErrProductCreate, err)
			return
		}

		c.JSON(http.StatusCreated, product)
	}
}
