package handler

import (
	"net/http"
	"strconv"

	"kart-challenge/internal/api/dto"
	"kart-challenge/internal/api/response"
	"kart-challenge/internal/domain/entity"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

const (
	ErrOrderInvalidInput       = "Invalid input"
	ErrOrderInvalidProductID   = "Invalid product ID"
	ErrOrderFailedCreateOrder  = "Failed to create order"
	ErrOrderFailedFetchProduct = "Failed to fetch products"
)

func (h *Handler) PlaceOrder() gin.HandlerFunc {
	return func(c *gin.Context) {
		var req dto.OrderReq
		if err := c.ShouldBindJSON(&req); err != nil {
			response.RespondError(c, http.StatusBadRequest, ErrOrderInvalidInput, err)
			return
		}

		// Verify coupon by cache
		if !h.Info.PromotionCache.IsPromotionCodeValid(req.CouponCode, 2) {
			response.RespondError(c, http.StatusBadRequest, ErrOrderInvalidInput, nil)
			return
		}

		orderID := uuid.NewString()
		order := entity.Order{
			ID:         orderID,
			CouponCode: req.CouponCode,
		}

		var productIDs []int

		for _, item := range req.Items {
			productIDInt, err := strconv.Atoi(item.ProductID)
			if err != nil {
				response.RespondError(c, http.StatusBadRequest, ErrOrderInvalidProductID, err)
				return
			}

			order.Items = append(order.Items, entity.OrderItem{
				ProductID: entity.ProductID(productIDInt),
				Quantity:  item.Quantity,
			})
			productIDs = append(productIDs, productIDInt)
		}

		if err := h.DB.Create(&order).Error; err != nil {
			response.RespondError(c, http.StatusInternalServerError, ErrOrderFailedCreateOrder, err)
			return
		}

		var products []entity.Product
		if err := h.DB.Where("id IN ?", productIDs).Find(&products).Error; err != nil {
			response.RespondError(c, http.StatusInternalServerError, ErrOrderFailedFetchProduct, err)
			return
		}

		order.Products = products
		response.RespondSuccess(c, order)
	}
}
